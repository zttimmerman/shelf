package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/web/pagecheck"
)

func at(day int) time.Time { return time.Date(2026, 5, day, 13, 4, 5, 0, time.FixedZone("", 3600)) }

// mixed is a directory with every kind of entry, in no useful order.
var mixed = []fsroot.Entry{
	{Name: "b.txt", Kind: fsroot.File, Size: 20, ModTime: at(3)},
	{Name: "zeta", Kind: fsroot.Dir, ModTime: at(1)},
	{Name: "link", Kind: fsroot.Link},
	{Name: "B.txt", Kind: fsroot.File, Size: 20, ModTime: at(3)},
	{Name: "Alpha", Kind: fsroot.Dir, ModTime: at(9)},
	{Name: "a.txt", Kind: fsroot.File, Size: 1500, ModTime: at(2)},
	{Name: "C.txt", Kind: fsroot.File, Size: 3, ModTime: at(4)},
	{Name: "pipe", Kind: fsroot.Other, ModTime: at(5)},
	{Name: "beta", Kind: fsroot.Dir, ModTime: at(5)},
}

const (
	listLimited    = "Partial listing: Shelf stopped at 10000 entries. The missing entries can belong anywhere in the list."
	listTimedOut   = "Shelf stopped reading after 10 seconds, so entries may be missing from anywhere in the list."
	listUnreadable = "Some entries could not be read, so their details are missing."
)

// notices are the notices on a page.
func notices(body string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`<p class="notice">([^<]*)</p>`).FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

var rowRe = regexp.MustCompile(`<tr><td class="pic">.*?</td><td>(?:<a href="([^"]*)">)?([^<]*)(?:</a>)?</td><td>([^<]*)</td><td>([^<]*)</td><td>(?:<time datetime="([^"]*)">([^<]*)</time>)?</td></tr>`)

// rows returns the listing's rows: link, name, kind, size, time and its text.
func rows(t *testing.T, body string) [][]string {
	t.Helper()
	var out [][]string
	for _, m := range rowRe.FindAllStringSubmatch(body, -1) {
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

func names(rows [][]string) string {
	var out []string
	for _, r := range rows {
		out = append(out, r[1])
	}
	return strings.Join(out, " ")
}

func TestListingRows(t *testing.T) {
	e := newEnv(t, "")
	e.files.dirs = map[string][]fsroot.Entry{"media/.": mixed, "media/a/b": mixed, "media/empty": nil}
	rec := e.do(request{login: alice, path: "/browse/media"})
	got := rows(t, rec.Body.String())
	for i, want := range [][]string{
		{"/browse/media/Alpha", "Alpha", "folder", "", "2026-05-09T12:04:05Z", "2026-05-09 12:04 UTC"},
		{"/browse/media/beta", "beta", "folder", "", "2026-05-05T12:04:05Z", "2026-05-05 12:04 UTC"},
		{"/browse/media/zeta", "zeta", "folder", "", "2026-05-01T12:04:05Z", "2026-05-01 12:04 UTC"},
		{"/view/media/a.txt", "a.txt", "file", "1.5 kB", "2026-05-02T12:04:05Z", "2026-05-02 12:04 UTC"},
		{"/view/media/B.txt", "B.txt", "file", "20 B", "2026-05-03T12:04:05Z", "2026-05-03 12:04 UTC"},
		{"/view/media/b.txt", "b.txt", "file", "20 B", "2026-05-03T12:04:05Z", "2026-05-03 12:04 UTC"},
		{"/view/media/C.txt", "C.txt", "file", "3 B", "2026-05-04T12:04:05Z", "2026-05-04 12:04 UTC"},
		{"", "link", "link", "", "", ""},
		{"", "pipe", "other", "", "2026-05-05T12:04:05Z", "2026-05-05 12:04 UTC"},
	} {
		if i >= len(got) || !slices.Equal(got[i], want) {
			t.Fatalf("row %d is not %q:\n%q", i, want, got)
		}
	}
	if len(got) != len(mixed) || strings.Contains(rec.Body.String(), "This folder is empty") || strings.Contains(rec.Body.String(), ">Up<") {
		t.Errorf("the top of the folder: %s", rec.Body)
	}
	// One directory is read, however many subfolders there are (E01-REQ-23).
	if want := []string{"media/."}; !slices.Equal(e.files.calls, want) {
		t.Errorf("read %q, want %q", e.files.calls, want)
	}

	body := e.do(request{login: alice, path: "/browse/media/a/b"}).Body.String()
	if got := rows(t, body); got[0][0] != "/browse/media/a/b/Alpha" {
		t.Errorf("a subfolder's subfolder opens %q", got[0][0])
	}
	if !strings.Contains(body, `<a class="up" href="/browse/media/a">Up</a>`) || !strings.Contains(body, "<h1>media/a/b</h1>") {
		t.Errorf("no Up link or heading: %s", body)
	}
	// An encoded slash is a slash after the one decode.
	e.files.calls = nil
	if rec := e.do(request{login: alice, path: "/browse/media/a%2Fb"}); rec.Code != 200 || rec.Body.String() != body || !slices.Equal(e.files.calls, []string{"media/a/b"}) {
		t.Errorf("a%%2Fb: %d, read %q", rec.Code, e.files.calls)
	}
	body = e.do(request{login: alice, path: "/browse/media/empty"}).Body.String()
	if len(rows(t, body)) != 0 || !strings.Contains(body, "This folder is empty") || !strings.Contains(body, `href="/browse/media">Up`) {
		t.Errorf("empty folder: %s", body)
	}
}

// pics returns what the first cell of each row holds: its link, the placeholder
// and the thumbnail's viewing link.
func pics(t *testing.T, body string) [][]string {
	t.Helper()
	re := regexp.MustCompile(`<tr><td class="pic">(?:<a href="([^"]*)" tabindex="-1" aria-hidden="true">)?<span class="thumb ([a-z]+)">(?:<img loading="lazy" src="` + regexp.QuoteMeta(filesOrigin) + `/f/([A-Za-z0-9_-]+)/thumb" alt="">)?</span>(?:</a>)?</td><td>`)
	var out [][]string
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		out = append(out, []string{html.UnescapeString(m[1]), m[2], m[3]})
	}
	if n := strings.Count(body, `<tr><td class="pic">`); n != len(out) {
		t.Fatalf("%d rows, but %d pictures read:\n%s", n, len(out), body)
	}
	return out
}

// TestThumbnails: JPEG, PNG and GIF files have a thumbnail and everything else a
// placeholder for its kind, and each leads where the name does (E02-REQ-32,
// E02-REQ-33). No file is opened.
func TestThumbnails(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	var entries []fsroot.Entry
	want := map[string][2]string{ // the placeholder, and whether there is a thumbnail
		"a.jpg": {"picture", "yes"}, "B.JPEG": {"picture", "yes"}, "c d?.png": {"picture", "yes"}, "e.gif": {"picture", "yes"},
		"f.webp": {"picture"}, "g.svg": {"picture"}, "h.mp4": {"video"}, "H.mkv": {"video"}, "i.mp3": {"audio"}, "j.pdf": {"file"}, "k": {"file"}, `back\slash.jpg`: {"picture"},
		strings.Repeat("a", 250) + ".jpg": {"picture", "yes"},
	}
	for name := range want {
		entries = append(entries, fsroot.Entry{Name: name, Kind: fsroot.File, ModTime: at(1)})
	}
	for name, kind := range map[string]fsroot.Kind{"folder.jpg": fsroot.Dir, "link.jpg": fsroot.Link, "pipe.jpg": fsroot.Other, "odd.jpg": fsroot.Unknown} {
		entries = append(entries, fsroot.Entry{Name: name, Kind: kind})
		want[name] = [2]string{string(kind)}
	}
	e.files.dirs = map[string][]fsroot.Entry{"media/a/b": entries}
	seen := map[string]bool{}
	for _, query := range []string{"", "?view=grid"} {
		body := e.do(request{login: alice, cookie: cookie, path: "/browse/media/a/b" + query}).Body.String()
		names, pics := rows(t, body), pics(t, body)
		if len(names) != len(want) {
			t.Fatalf("%d rows, want %d", len(names), len(want))
		}
		for i, row := range names {
			name, pic := row[1], pics[i]
			if pic[0] != row[0] || pic[1] != want[name][0] || (pic[2] != "") != (want[name][1] != "") {
				t.Errorf("%s leads to %q, and its picture is %q, want %q", name, row[0], pic, want[name])
			}
			if pic[2] == "" {
				continue
			}
			if got, ok := e.links.Verify(pic[2]); !ok || got.Folder != "media" || got.Path != "a/b/"+name || seen[pic[2]] {
				t.Errorf("%s: a link to %q", name, got.Path)
			}
			seen[pic[2]] = true
		}
	}
	for _, call := range e.files.calls {
		if strings.HasPrefix(call, "open") {
			t.Errorf("the listing opened a file: %s", call)
		}
	}

	// A path that no link can hold gets the placeholder.
	deep := strings.Repeat(strings.Repeat("a", 250)+"/", 28) + "b"
	e.files.dirs = map[string][]fsroot.Entry{"media/" + deep: {{Name: "a.jpg", Kind: fsroot.File}}}
	rec := e.do(request{login: alice, cookie: cookie, path: "/browse/media/" + deep})
	if got := pics(t, rec.Body.String()); rec.Code != 200 || len(got) != 1 || got[0][1] != "picture" || got[0][2] != "" {
		t.Errorf("a long path: %d, %q", rec.Code, got)
	}
}

// TestThumbnailAccess: an account without the folder gets no link to a thumbnail
// in it (E02-REQ-45, threat I1).
func TestThumbnailAccess(t *testing.T) {
	e := newEnv(t, "")
	e.files.dirs = map[string][]fsroot.Entry{"private/.": {{Name: "a.jpg", Kind: fsroot.File}}, "media/.": {{Name: "b.jpg", Kind: fsroot.File}}}
	if got := pics(t, e.do(request{login: alice, path: "/browse/private"}).Body.String()); len(got) != 1 || got[0][2] == "" {
		t.Fatalf("alice sees %q, so this checks nothing", got)
	}
	e.files.found.Matches = []fsroot.Match{{Dir: ".", Name: "a.jpg", Kind: fsroot.File}}
	if got := pics(t, e.do(request{login: alice, path: "/search/private?q=jpg"}).Body.String()); len(got) != 1 || got[0][2] == "" {
		t.Fatalf("alice finds %q, so this checks nothing", got)
	}
	cookie := e.signIn(t, bob)
	for _, path := range []string{"/browse/private", "/search/private?q=jpg"} {
		wantErrorPage(t, e.do(request{login: bob, cookie: cookie, path: path}), 404, e.lastID(t))
	}
	for _, path := range []string{"/", "/browse/private", "/search/private?q=jpg", "/browse/media", "/browse/kids", "/search/media?q=jpg"} {
		body := e.do(request{login: bob, cookie: cookie, path: path}).Body.String()
		for _, m := range regexp.MustCompile(`/f/([A-Za-z0-9_-]+)`).FindAllStringSubmatch(body, -1) {
			if got, ok := e.links.Verify(m[1]); !ok || got.Folder != "media" {
				t.Errorf("bob's %s has a link to %s/%s", path, got.Folder, got.Path)
			}
		}
	}
}

// TestGrid: the choice stays in every link of the listing and the detailed view,
// and changes only how the page looks (E02-REQ-34).
func TestGrid(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	e.files.dirs = map[string][]fsroot.Entry{"media/sub": mixed}
	e.files.regular = []string{"media/sub/a.txt"}
	e.files.listing = fsroot.Listing{Limited: true}
	get := func(path string) string {
		t.Helper()
		rec := e.do(request{login: alice, cookie: cookie, path: path})
		if rec.Code != 200 {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	link := func(path, text string, current bool) string {
		mark := ""
		if current {
			mark = ` aria-current="true"`
		}
		return `<a href="` + html.EscapeString(path) + `"` + mark + `>` + text + `</a>`
	}
	for _, c := range []struct {
		query      string
		grid       bool
		rows, cols string // the two layout links' queries
	}{
		{"", false, "", "?view=grid"},
		{"?view=rows", false, "", "?view=grid"}, {"?view=GRID", false, "", "?view=grid"}, {"?view=%22%3E", false, "", "?view=grid"},
		{"?view=grid", true, "", "?view=grid"},
		{"?sort=size&dir=desc", false, "?sort=size&dir=desc", "?sort=size&dir=desc&view=grid"},
		{"?view=grid&dir=desc&sort=size", true, "?sort=size&dir=desc", "?sort=size&dir=desc&view=grid"},
	} {
		body := get("/browse/media/sub" + c.query)
		if got := strings.Contains(body, `<table class="listing pics files grid">`); got != c.grid || !got && !strings.Contains(body, `<table class="listing pics files">`) {
			t.Errorf("%s: a grid %v, want %v", c.query, got, c.grid)
		}
		for _, want := range []string{link("/browse/media/sub"+c.rows, "Rows", !c.grid), link("/browse/media/sub"+c.cols, "Grid", c.grid)} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %s in %s", c.query, want, body)
			}
		}
		// Everything else on the page keeps the choice.
		body = strings.Replace(body, link("/browse/media/sub"+c.rows, "Rows", !c.grid), "", 1)
		body = strings.Replace(body, link("/browse/media/sub"+c.cols, "Grid", c.grid), "", 1)
		n := 0
		for _, m := range regexp.MustCompile(`href="(/(?:browse|view)/[^"]*)"`).FindAllStringSubmatch(body, -1) {
			if n++; strings.HasSuffix(html.UnescapeString(m[1]), "view=grid") != c.grid {
				t.Errorf("%s: the link %s", c.query, m[1])
			}
		}
		if n != 1+3+2*7 { // Up, the headers, and each folder and file twice
			t.Errorf("%s: %d links", c.query, n)
		}

		// The same entries, order and notices.
		other := get("/browse/media/sub" + c.rows)
		if a, b := names(rows(t, body)), names(rows(t, other)); a != b || !slices.Equal(notices(body), notices(other)) || len(notices(body)) != 1 {
			t.Errorf("%s shows %q and %q, want %q and %q", c.query, a, notices(body), b, notices(other))
		}

		// And back from the detailed view.
		file := html.UnescapeString(regexp.MustCompile(`href="(/view/media/sub/a\.txt[^"]*)"`).FindStringSubmatch(body)[1])
		back := html.UnescapeString(regexp.MustCompile(`<a class="up" href="([^"]*)"`).FindStringSubmatch(get(file))[1])
		want := "/browse/media/sub" + c.rows
		if c.grid {
			want = "/browse/media/sub" + c.cols
		}
		if back != want {
			t.Errorf("%s: %s leads back to %s, want %s", c.query, file, back, want)
		}
	}
}

func TestListingOrder(t *testing.T) {
	const (
		up   = "Alpha beta zeta a.txt B.txt b.txt C.txt link pipe"
		down = "zeta beta Alpha pipe link C.txt b.txt B.txt a.txt"
	)
	e := newEnv(t, "")
	e.files.dirs = map[string][]fsroot.Entry{"media/sub": mixed}
	cookie := e.signIn(t, alice)
	for _, c := range []struct {
		query, want string
		keep        string // the end of the page's own links
		sorted      string // the header of the sorted column
		flip        string // where that header leads
	}{
		{"", up, "", "Name ascending", "?sort=name&dir=desc"},
		{"?sort=name", up, "?sort=name&dir=asc", "Name ascending", "?sort=name&dir=desc"},
		{"?sort=name&dir=asc", up, "?sort=name&dir=asc", "Name ascending", "?sort=name&dir=desc"},
		{"?sort=name&dir=desc", down, "?sort=name&dir=desc", "Name descending", "?sort=name&dir=asc"},
		{"?dir=desc", down, "?sort=name&dir=desc", "Name descending", "?sort=name&dir=asc"},
		{"?sort=size&dir=asc", "Alpha beta zeta C.txt B.txt b.txt a.txt link pipe", "?sort=size&dir=asc", "Size ascending", "?sort=size&dir=desc"},
		{"?sort=size&dir=desc", "Alpha beta zeta a.txt B.txt b.txt C.txt link pipe", "?sort=size&dir=desc", "Size descending", "?sort=size&dir=asc"},
		{"?sort=time&dir=asc", "zeta beta Alpha a.txt B.txt b.txt C.txt pipe link", "?sort=time&dir=asc", "Modified ascending", "?sort=time&dir=desc"},
		{"?sort=time&dir=desc", "Alpha beta zeta pipe C.txt B.txt b.txt a.txt link", "?sort=time&dir=desc", "Modified descending", "?sort=time&dir=asc"},
		{"?sort=size&dir=sideways", "Alpha beta zeta C.txt B.txt b.txt a.txt link pipe", "?sort=size&dir=asc", "Size ascending", "?sort=size&dir=desc"},
		{"?sort=type", up, "", "Name ascending", "?sort=name&dir=desc"},
		{"?sort=SIZE&dir=DESC", up, "", "Name ascending", "?sort=name&dir=desc"},
		{"?sort=%22%3E%3Cscript%3E&dir=%00", up, "", "Name ascending", "?sort=name&dir=desc"},
		{"?sort=%zz;&dir", up, "", "Name ascending", "?sort=name&dir=desc"},
	} {
		t.Run(c.query, func(t *testing.T) {
			rec := e.do(request{login: alice, cookie: cookie, path: "/browse/media/sub" + c.query})
			body := rec.Body.String()
			got := rows(t, body)
			if rec.Code != 200 || names(got) != c.want {
				t.Fatalf("%d, order %q, want %q", rec.Code, names(got), c.want)
			}
			// Subfolders, files and Up keep the order (E01-REQ-24, E02-REQ-03).
			for _, r := range got {
				if r[2] == "file" && r[0] != "/view/media/sub/"+r[1]+c.keep {
					t.Errorf("file link %q, want the end %q", r[0], c.keep)
				}
				if r[2] == "folder" && r[0] != "/browse/media/sub/"+r[1]+c.keep {
					t.Errorf("subfolder link %q, want the end %q", r[0], c.keep)
				}
			}
			if want := `href="` + html.EscapeString("/browse/media"+c.keep) + `">Up`; !strings.Contains(body, want) {
				t.Errorf("no %s in %s", want, body)
			}
			// Each header sorts by its column, and the sorted one flips.
			name, dir, _ := strings.Cut(c.sorted, " ")
			for column, key := range map[string]string{"Name": "name", "Size": "size", "Modified": "time"} {
				aria, to := "", "?sort="+key+"&dir=asc"
				if column == name {
					aria, to = ` aria-sort="`+dir+`"`, c.flip
				}
				want := `<th scope="col"` + aria + `><a href="` + html.EscapeString("/browse/media/sub"+to) + `">` + column + `</a></th>`
				if !strings.Contains(body, want) {
					t.Errorf("no header %s in %s", want, body)
				}
			}
			if strings.Count(body, "aria-sort") != 1 || !strings.Contains(body, `<th scope="col">Type</th>`) {
				t.Errorf("headers: %s", body)
			}
		})
	}
}

// TestBadPaths sends the attack corpus as a client would. The answer is 404
// and fsroot is never asked (INV-04, threat T1).
func TestBadPaths(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	for _, p := range []string{
		"", "/", "/etc", "/etc/passwd", "a/", "a//b", ".", "./a", "a/.", "a/./b",
		"..", "../", "../..", "../private", "a/..", "a/../b", "a/../../../etc/passwd",
		"%2e", "%2e%2e", "%2E%2E", ".%2e", "%2e%2e/", "%2e%2e/%2e%2e/etc/passwd", "a/%2e%2e/b", "%2e%2e%2fprivate", "..%2f..%2fetc", "%2e%2e%5cetc",
		"%2f", "%2fetc%2fpasswd", "a%2f", "a%2f%2fb",
		"%00", "a%00", "a%00/b", "..%00", "a%00.jpg",
		`\`, `..\..\etc`, "%5c", "a%5cb", "..%5c", "..%5c..%5cetc", "C:%5c", "%5c%5cserver%5cshare",
		"%ff", "a/%ff", "%c0%ae%c0%ae", "%c0%ae%c0%ae/etc/passwd", "..%c0%afetc", "%c1%9c", "%e0%80%ae%e0%80%ae/etc", "%f0%80%80%ae/etc", "%ed%a0%80",
	} {
		for _, path := range []string{"/browse/media/" + p, "/search/media/" + p + "?q=x", "/search/media/" + p, "/view/media/" + p} {
			rec := e.do(request{login: alice, cookie: cookie, path: path})
			if rec.Code != 404 || rec.Header().Get("Location") != "" {
				t.Errorf("%q: %d, Location %q", path, rec.Code, rec.Header().Get("Location"))
			}
		}
	}
	for _, p := range []string{"/..", "/%2e%2e", "/../etc", "/%2fetc", "/media%2f..%2fprivate", "//etc"} {
		for _, path := range []string{"/browse" + p, "/search" + p + "?q=x", "/view" + p} {
			if rec := e.do(request{login: alice, cookie: cookie, path: path}); rec.Code != 404 {
				t.Errorf("%q: %d", path, rec.Code)
			}
		}
	}
	if len(e.files.calls) != 0 {
		t.Errorf("fsroot was asked for %q", e.files.calls)
	}
}

// TestLookAlikePaths: these are ordinary names, passed on as they are. They
// answer 404 unless a directory has exactly that name.
func TestLookAlikePaths(t *testing.T) {
	e := newEnv(t, "")
	e.files.dirs = map[string][]fsroot.Entry{}
	cookie := e.signIn(t, alice)
	for sent, name := range map[string]string{
		"%252e%252e":         "%2e%2e",
		"%252e%252e%252fetc": "%2e%2e%2fetc",
		"%252e%252e/etc":     "%2e%2e/etc",
		"%EF%BC%8E%EF%BC%8E": "．．",
		"%E2%80%A5/etc":      "‥/etc",
		"%E2%80%A4%E2%80%A4": "․․",
		"...":                "...",
	} {
		for _, want := range []int{404, 200} {
			if want == 200 {
				e.files.dirs["media/"+name] = nil
			}
			e.files.calls = nil
			rec := e.do(request{login: alice, cookie: cookie, path: "/browse/media/" + sent})
			if rec.Code != want || !slices.Equal(e.files.calls, []string{"media/" + name}) {
				t.Errorf("%s: %d, asked for %q; want %d and %q", sent, rec.Code, e.files.calls, want, name)
			}
		}
	}
}

// TestHardNames: every name is shown, escaped, with what cannot be seen marked.
// A folder's link opens exactly that folder, and a file's that file (threat I3).
func TestHardNames(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	marked := map[string]string{
		"new\nline": "new\uFFFDline", "tab\t": "tab\uFFFD", "\u202egpj.exe": "\uFFFDgpj.exe", " ": "\u2423",
	}
	for _, n := range []string{
		"plain", "with space", "q?x=1", "hash#1", "per%cent", "%2e%2e", "a&b=c;d", "plus+", "quote'\"", "ünï", "new\nline", "tab\t", ":", "javascript:alert(1)",
		`<img src=x onerror=alert(1)>.jpg`, "\u202egpj.exe", "...", " ", "~", "*", "@", "$", ",",
	} {
		e.files.dirs = map[string][]fsroot.Entry{
			"media/sub":      {{Name: n, Kind: fsroot.Dir, ModTime: at(1)}, {Name: n, Kind: fsroot.File, ModTime: at(1)}},
			"media/sub/" + n: {},
		}
		e.files.regular = []string{"media/sub/" + n}
		want := cmp.Or(marked[n], n)
		body := e.do(request{login: alice, cookie: cookie, path: "/browse/media/sub?sort=time&dir=desc"}).Body.String()
		got := rows(t, body)
		if len(got) != 2 || got[0][1] != want || got[1][1] != want {
			t.Errorf("%q: rows %q", n, got)
			continue
		}
		e.files.calls = nil
		rec := e.do(request{login: alice, cookie: cookie, path: got[0][0]})
		if rec.Code != 200 || !slices.Equal(e.files.calls, []string{"media/sub/" + n}) {
			t.Errorf("%q: its link %q answers %d and opens %q", n, got[0][0], rec.Code, e.files.calls)
		}
		if p := pagecheck.Check(rec.Body.String()); len(p) > 0 {
			t.Errorf("%q: page check: %q", n, p)
		}
		e.files.calls = nil
		rec = e.do(request{login: alice, cookie: cookie, path: got[1][0]})
		if rec.Code != 200 || !slices.Equal(e.files.calls, []string{"open media/sub/" + n}) {
			t.Errorf("%q: its link %q answers %d and opens %q", n, got[1][0], rec.Code, e.files.calls)
		}
		if p := pagecheck.Check(rec.Body.String()); len(p) > 0 {
			t.Errorf("%q: page check of the view: %q", n, p)
		}
	}

	// No address can hold these names, so they have no link.
	e.files.dirs = map[string][]fsroot.Entry{"media/.": {{Name: "bad\xff<b>", Kind: fsroot.File}, {Name: `back\slash`, Kind: fsroot.File}}}
	got := rows(t, e.do(request{login: alice, cookie: cookie, path: "/browse/media"}).Body.String())
	if len(got) != 2 || got[0][0] != "" || got[0][1] != `back\slash` || got[1][0] != "" || got[1][1] != "bad\uFFFD<b>" {
		t.Errorf("names with no address: %q", got)
	}
}

// TestListingFailure: a fault is a 500, with the cause in the log only.
func TestListingFailure(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	e.files.err = errors.New("openat: permission denied")
	rec := e.do(request{login: alice, cookie: cookie, path: "/browse/media/secret-name"})
	id := e.lastID(t)
	wantErrorPage(t, rec, http.StatusInternalServerError, id)
	if strings.Contains(rec.Body.String(), "permission") {
		t.Errorf("the page gives the cause: %s", rec.Body)
	}
	if !strings.Contains(e.log.String(), fmt.Sprintf(`"msg":"listing failed","request_id":%q,"error":"openat: permission denied"`, id)) || strings.Contains(e.log.String(), "secret-name") {
		t.Errorf("want the cause under the request ID, and no path: %s", &e.log)
	}
}

func TestListingNotices(t *testing.T) {
	denied := errors.New("fstatat: permission denied")
	for _, c := range []struct {
		listing fsroot.Listing
		want    []string
	}{
		{fsroot.Listing{}, nil},
		{fsroot.Listing{Limited: true}, []string{listLimited}},
		{fsroot.Listing{Unreadable: 3, Cause: denied}, []string{listUnreadable}},
		{fsroot.Listing{Limited: true, Unreadable: 1, Cause: denied}, []string{listLimited, listUnreadable}},
	} {
		e := newEnv(t, "")
		e.files.listing = c.listing
		e.files.dirs = map[string][]fsroot.Entry{"media/secret-dir": {
			{Name: "secret-name", Kind: fsroot.Unknown}, {Name: "z.txt", Kind: fsroot.File, Size: 1, ModTime: at(1)}, {Name: "sub", Kind: fsroot.Dir, ModTime: at(1)},
		}}
		rec := e.do(request{login: alice, path: "/browse/media/secret-dir"})
		body := rec.Body.String()
		got := rows(t, body)
		if rec.Code != 200 || !slices.Equal(notices(body), c.want) || strings.Contains(body, "permission") {
			t.Errorf("%+v: %d, notices %q", c.listing, rec.Code, notices(body))
		}
		// Not a folder as far as Shelf knows, so it has no link and comes after them.
		if len(got) != 3 || !slices.Equal(got[1], []string{"", "secret-name", "unknown", "", "", ""}) {
			t.Errorf("rows %q", got)
		}
		if e.files.limit != 10_000 {
			t.Errorf("limit %d, want 10,000", e.files.limit)
		}
		// One line for the faults, with no path and no name (INV-14).
		line := fmt.Sprintf(`"level":"WARN","msg":"listing could not read some entries","request_id":%q,"count":%d,"error":"fstatat: permission denied"`, e.lastID(t), c.listing.Unreadable)
		if n := strings.Count(e.log.String(), "WARN"); (n == 1) != (c.listing.Unreadable > 0) || n > 1 || (n == 1) != strings.Contains(e.log.String(), line) {
			t.Errorf("log: %s", &e.log)
		}
		if strings.Contains(e.log.String(), "secret") {
			t.Errorf("a path or a name is in the log: %s", &e.log)
		}
	}
}

// TestListingTimeLimit: on a fake clock, a listing that would never end stops
// after exactly 10 s, with what it read. It never says that the folder is empty.
func TestListingTimeLimit(t *testing.T) {
	for _, read := range [][]fsroot.Entry{mixed, nil} {
		synctest.Test(t, func(t *testing.T) {
			e := newEnv(t, "")
			e.files.dirs = map[string][]fsroot.Entry{"media/.": read}
			e.files.during = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
			begin := time.Now()
			rec := e.do(request{login: alice, path: "/browse/media"})
			if d := time.Since(begin); d != 10*time.Second {
				t.Errorf("stopped after %s", d)
			}
			body := rec.Body.String()
			if rec.Code != 200 || len(rows(t, body)) != len(read) || !slices.Equal(notices(body), []string{listTimedOut}) || strings.Contains(body, "This folder is empty") {
				t.Errorf("%d %s", rec.Code, body)
			}
			if strings.Contains(e.log.String(), "listing canceled") {
				t.Errorf("logged as a cancel: %s", &e.log)
			}
		})
	}
}

func TestListingCanceled(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	e.log.Reset()
	ctx, leave := context.WithCancel(t.Context())
	e.files.dirs = map[string][]fsroot.Entry{"media/secret-dir": mixed}
	e.files.listing = fsroot.Listing{Unreadable: 1, Cause: errors.New("fstatat: permission denied")}
	e.files.during = func(ctx context.Context) error {
		leave()
		<-ctx.Done()
		return ctx.Err()
	}
	rec := e.do(request{login: alice, cookie: cookie, path: "/browse/media/secret-dir", ctx: ctx})
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", rec.Code)
	}
	line := fmt.Sprintf(`"level":"INFO","msg":"listing canceled","request_id":%q}`, e.lastID(t))
	// That line and the request's own.
	if log := e.log.String(); !strings.Contains(log, line) || strings.Count(log, "\n") != 2 || strings.Contains(log, "secret") {
		t.Errorf("want one line about the cancel, with no path: %s", log)
	}
}

func TestSizeText(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1.0 kB", 1549: "1.5 kB", 999_949: "999.9 kB", 999_950: "1.0 MB", 999_999: "1.0 MB",
		1_000_000: "1.0 MB", 4_700_000_000: "4.7 GB", 1<<63 - 1: "9.2 EB",
	} {
		if got := sizeText(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
