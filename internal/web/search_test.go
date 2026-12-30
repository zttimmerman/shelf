package web

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/web/pagecheck"
)

var resultRe = regexp.MustCompile(`<tr><td class="pic">.*?</td><td>(?:<a href="([^"]*)">)?([^<]*)(?:</a>)?</td><td>([^<]*)</td><td>(?:<a href="([^"]*)">)?([^<]*)(?:</a>)?</td></tr>`)

// results returns the rows of a results page: link, name, kind, the link to
// the location and the location.
func results(t *testing.T, body string) [][]string {
	t.Helper()
	var out [][]string
	for _, m := range resultRe.FindAllStringSubmatch(body, -1) {
		for i := range m {
			m[i] = html.UnescapeString(m[i])
		}
		out = append(out, m[1:])
	}
	if n := strings.Count(body, `<tr><td class="pic">`); n != len(out) {
		t.Fatalf("%d rows, but %d read:\n%s", n, len(out), body)
	}
	if p := pagecheck.Check(body); len(p) > 0 {
		t.Errorf("page check: %q", p)
	}
	return out
}

func TestSearchResults(t *testing.T) {
	e := newEnv(t, "")
	e.files.dirs = map[string][]fsroot.Entry{"media/a/b": nil}
	e.files.found.Matches = []fsroot.Match{ // in no useful order
		{Dir: "a b", Name: "Note.txt", Kind: fsroot.File},
		{Dir: "a/b", Name: "notes", Kind: fsroot.Dir},
		{Dir: "a", Name: "note-2", Kind: fsroot.Other},
		{Dir: "a", Name: "Note-1", Kind: fsroot.File},
		{Dir: ".", Name: "NOTES", Kind: fsroot.Dir},
		{Dir: ".", Name: "other", Kind: fsroot.File},
		{Dir: "bad\xff", Name: "note", Kind: fsroot.Dir},
		{Dir: "B", Name: `note\`, Kind: fsroot.Dir},
		{Dir: "q?#%41/<b>", Name: "note", Kind: fsroot.Dir},
	}
	want := [][]string{
		{"/browse/media/NOTES", "NOTES", "folder", "/browse/media", "media"},
		{"/view/media/a/Note-1", "Note-1", "file", "/browse/media/a", "media/a"},
		{"", "note-2", "other", "/browse/media/a", "media/a"},
		{"/browse/media/a/b/notes", "notes", "folder", "/browse/media/a/b", "media/a/b"},
		{"/view/media/a%20b/Note.txt", "Note.txt", "file", "/browse/media/a%20b", "media/a b"},
		{"", `note\`, "folder", "/browse/media/B", "media/B"}, // no address can hold it
		{"", "note", "folder", "", "media/bad\uFFFD"},
		{"/browse/media/q%3F%23%2541/%3Cb%3E/note", "note", "folder", "/browse/media/q%3F%23%2541/%3Cb%3E", "media/q?#%41/<b>"},
	}
	for _, q := range []string{"note", "NOTE", "+nOtE%20", "note&q=other", "note&sort=size"} {
		body := e.do(request{login: alice, path: "/search/media?q=" + q}).Body.String()
		got := results(t, body)
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s:\n%q\nwant\n%q", q, got, want)
		}
		if strings.Contains(body, `class="notice"`) || strings.Contains(body, "No names found") {
			t.Errorf("%s: a notice about a full search: %s", q, body)
		}
	}
	if e.files.limit != 500 {
		t.Errorf("limit %d, want 500", e.files.limit)
	}

	// The page says what was searched, and searches the same place again.
	for path, want := range map[string][]string{
		"/search/media":     {"<h1>Search media</h1>", `action="/search/media"`, `href="/browse/media">Back`},
		"/search/media/a/b": {"<h1>Search media/a/b</h1>", `action="/search/media/a/b"`, `href="/browse/media/a/b">Back`},
	} {
		body := e.do(request{login: alice, path: path + "?q=+nothing"}).Body.String()
		for _, w := range append(want, `value="nothing"`, "No names found that contain <strong>nothing</strong>") {
			if !strings.Contains(body, w) {
				t.Errorf("%s: no %s in %s", path, w, body)
			}
		}
	}
	// Both ends of the search box: a listing has it too.
	for path, action := range map[string]string{"/browse/media": "/search/media", "/browse/media/a/b?sort=size": "/search/media/a/b"} {
		if body := e.do(request{login: alice, path: path}).Body.String(); !strings.Contains(body, `method="get" action="`+action+`"`) || !strings.Contains(body, `name="q" value=""`) {
			t.Errorf("%s has no search box for %s: %s", path, action, body)
		}
	}
}

// TestSearchPictures: results have the same pictures as a listing, each with a
// link to that file alone, and no file is opened (E02-REQ-32, E02-REQ-33).
func TestSearchPictures(t *testing.T) {
	e := newEnv(t, "")
	e.files.found.Matches = []fsroot.Match{
		{Dir: ".", Name: "x.jpg", Kind: fsroot.Dir},
		{Dir: "a", Name: "x.PNG", Kind: fsroot.File},
		{Dir: "a", Name: "x.mkv", Kind: fsroot.File},
		{Dir: "a", Name: "x.pdf", Kind: fsroot.File},
		{Dir: "a", Name: `x\.jpg`, Kind: fsroot.File}, // no address can hold it
		{Dir: "b c", Name: "x.jpg", Kind: fsroot.File},
	}
	want := [][]string{ // where it leads, the placeholder, and the file of the thumbnail
		{"/browse/media/x.jpg", "folder", ""},
		{"/view/media/a/x.mkv", "video", ""},
		{"/view/media/a/x.pdf", "file", ""},
		{"/view/media/a/x.PNG", "picture", "media/a/x.PNG"},
		{"", "picture", ""},
		{"/view/media/b%20c/x.jpg", "picture", "media/b c/x.jpg"},
	}
	got := pics(t, e.do(request{login: alice, path: "/search/media?q=x"}).Body.String())
	for _, pic := range got {
		if pic[2] == "" {
			continue
		}
		target, ok := e.links.Verify(pic[2])
		if !ok {
			t.Errorf("a bad link for %s", pic[0])
		}
		pic[2] = target.Folder + "/" + target.Path
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%q\nwant\n%q", got, want)
	}
	for _, call := range e.files.calls {
		if strings.HasPrefix(call, "open") {
			t.Errorf("the search opened a file: %s", call)
		}
	}
}

// TestSearchCase: some letters have more than two forms (E01-REQ-29).
func TestSearchCase(t *testing.T) {
	e := newEnv(t, "")
	for _, c := range []struct {
		query, name string
		found       bool
	}{
		{"ΟΔΟΣ", "οδος", true},
		{"οδος", "ΟΔΟΣ", true},
		{"οδοσ", "οδος", true},
		{"ÜNÏ", "ünï", true},
		{"ünï", "ÜNÏ", true},
		{"k", "\u212a", true}, // the Kelvin sign
		{"\u212a", "K", true},
		{"istanbul", "İstanbul", true},
		{"[z", "{Z", false}, // 32 apart, as letters are
		{"uni", "ünï", false},
	} {
		e.files.found.Matches = []fsroot.Match{{Dir: ".", Name: c.name, Kind: fsroot.File}}
		body := e.do(request{login: alice, path: "/search/media?q=" + url.QueryEscape(c.query)}).Body.String()
		if got := len(results(t, body)) == 1; got != c.found {
			t.Errorf("%q finds %q: %v, want %v", c.query, c.name, got, c.found)
		}
	}
}

// TestSearchWithoutQuery: the page and its box, and no walk.
func TestSearchWithoutQuery(t *testing.T) {
	e := newEnv(t, "")
	for _, q := range []string{"", "?q", "?q=", "?q=%20+%09", "?Q=x", "?q=%zz"} {
		rec := e.do(request{login: alice, path: "/search/media" + q})
		if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, `name="q" value=""`) || strings.Contains(body, "No names found") || len(results(t, body)) != 0 {
			t.Errorf("%q: %d %s", q, rec.Code, body)
		}
	}
	if len(e.files.calls) != 0 {
		t.Errorf("fsroot was asked for %q", e.files.calls)
	}
}

// TestSearchQueryIsText: the query is shown as text, wherever it is (I3).
func TestSearchQueryIsText(t *testing.T) {
	e := newEnv(t, "")
	for _, q := range []string{"<script>alert(1)</script>", `"><img src=x onerror=alert(1)>`, "' onfocus=alert(1) autofocus '", "bad\xff", "{{.}}"} {
		e.files.found.Matches = nil
		for range 2 { // without a result, then with one
			body := e.do(request{login: alice, path: "/search/media?q=" + url.QueryEscape(q)}).Body.String()
			results(t, body) // checks the page
			m := regexp.MustCompile(`name="q" value="([^"]*)"`).FindStringSubmatch(body)
			if want := strings.ToValidUTF8(q, "\uFFFD"); m == nil || html.UnescapeString(m[1]) != want || strings.Contains(body, "<script>alert") || strings.Contains(body, "<img") {
				t.Errorf("%q: the box holds %q in %s", q, m, body)
			}
			e.files.found.Matches = []fsroot.Match{{Dir: ".", Name: q, Kind: fsroot.File}}
		}
	}
}

func TestSearchNotices(t *testing.T) {
	const (
		limited    = "Partial results: the search stopped at 500 results."
		unreadable = "Some folders or links could not be read, so results may be missing."
	)
	for _, c := range []struct {
		found fsroot.Found
		want  []string
	}{
		{fsroot.Found{}, nil},
		{fsroot.Found{Limited: true}, []string{limited}},
		{fsroot.Found{Unreadable: 3, Cause: errors.New("openat: permission denied")}, []string{unreadable}},
		{fsroot.Found{Limited: true, Unreadable: 1, Cause: errors.New("openat: permission denied")}, []string{limited, unreadable}},
	} {
		e := newEnv(t, "")
		c.found.Matches = []fsroot.Match{{Dir: "secret-dir", Name: "secret-name", Kind: fsroot.File}}
		e.files.found = c.found
		rec := e.do(request{login: alice, path: "/search/media?q=secret-n"})
		body := rec.Body.String()
		got := notices(body)
		if rec.Code != 200 || !slices.Equal(got, c.want) || len(results(t, body)) != 1 || strings.Contains(body, "permission") {
			t.Errorf("%+v: %d, notices %q", c.found, rec.Code, got)
		}
		// One line for the faults, with no path and no query (INV-14).
		line := fmt.Sprintf(`"level":"WARN","msg":"search could not read some folders or links","request_id":%q,"count":%d,"error":"openat: permission denied"`, e.lastID(t), c.found.Unreadable)
		if n := strings.Count(e.log.String(), "WARN"); (n == 1) != (c.found.Unreadable > 0) || n > 1 || (n == 1) != strings.Contains(e.log.String(), line) {
			t.Errorf("log: %s", &e.log)
		}
		if strings.Contains(e.log.String(), "secret") {
			t.Errorf("a path or the query is in the log: %s", &e.log)
		}
	}
}

// TestSearchTimeLimit: on a fake clock, a search that would never end stops
// after exactly 10 s, with what it found.
func TestSearchTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, "")
		e.files.found.Matches = []fsroot.Match{{Dir: "a", Name: "x", Kind: fsroot.File}}
		e.files.during = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
		begin := time.Now()
		rec := e.do(request{login: alice, path: "/search/media?q=x"})
		if d := time.Since(begin); d != 10*time.Second {
			t.Errorf("stopped after %s", d)
		}
		body := rec.Body.String()
		if rec.Code != 200 || len(results(t, body)) != 1 || !strings.Contains(body, "Partial results: the search stopped after 10 seconds.") {
			t.Errorf("%d %s", rec.Code, body)
		}
		if strings.Contains(e.log.String(), "search canceled") {
			t.Errorf("logged as a cancel: %s", &e.log)
		}
	})
}

func TestSearchCanceled(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	e.log.Reset()
	ctx, leave := context.WithCancel(t.Context())
	e.files.found = fsroot.Found{Unreadable: 1, Cause: errors.New("openat: permission denied")}
	e.files.during = func(ctx context.Context) error {
		leave()
		<-ctx.Done()
		return ctx.Err()
	}
	rec := e.do(request{login: alice, cookie: cookie, path: "/search/media?q=secret-name", ctx: ctx})
	if rec.Code == 200 {
		t.Error("a canceled search is logged like a finished one")
	}
	line := fmt.Sprintf(`"level":"INFO","msg":"search canceled","request_id":%q}`, e.lastID(t))
	// That line and the request's own.
	if log := e.log.String(); !strings.Contains(log, line) || strings.Count(log, "\n") != 2 || strings.Contains(log, "secret-name") {
		t.Errorf("want one line about the cancel, with no query: %s", log)
	}
}

func TestSearchFailure(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	e.files.dirs = map[string][]fsroot.Entry{"media/secret-dir": nil}
	e.files.err = errors.New("openat: permission denied")
	rec := e.do(request{login: alice, cookie: cookie, path: "/search/media/secret-dir?q=secret-name"})
	id := e.lastID(t)
	wantErrorPage(t, rec, http.StatusInternalServerError, id)
	if strings.Contains(rec.Body.String(), "permission") {
		t.Errorf("the page gives the cause: %s", rec.Body)
	}
	if !strings.Contains(e.log.String(), fmt.Sprintf(`"msg":"search failed","request_id":%q,"error":"openat: permission denied"`, id)) || strings.Contains(e.log.String(), "secret") {
		t.Errorf("want the cause under the request ID, and no path or query: %s", &e.log)
	}
}
