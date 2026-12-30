package web

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/web/pagecheck"
)

const filesOrigin = "https://shelf.example.ts.net:8443"

var shownRe = regexp.MustCompile(`(?:<img class="photo"|<(?:video|audio) class="player") src="` + regexp.QuoteMeta(filesOrigin) + `/f/([A-Za-z0-9_-]+)" `)

// linkOf returns the viewing link on a page, or "". A page without one names
// the files port nowhere.
func linkOf(t *testing.T, body string) string {
	t.Helper()
	m := shownRe.FindStringSubmatch(body)
	if m == nil {
		if strings.Contains(body, "8443") || strings.Contains(body, "/f/") || strings.Contains(body, "<img") || strings.Contains(body, "<video") || strings.Contains(body, "<audio") {
			t.Errorf("a files-port address on a page that shows no file: %s", body)
		}
		return ""
	}
	return m[1]
}

func TestView(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	for _, c := range []struct {
		path, address string // the file, and its page
		name, dir     string // as shown
		back          string
	}{
		{"media/a.jpg", "/view/media/a.jpg", "a.jpg", "media", "/browse/media"},
		{"media/2024/trip/B.SVG", "/view/media/2024/trip/B.SVG?sort=size&dir=desc", "B.SVG", "media/2024/trip", "/browse/media/2024/trip?sort=size&dir=desc"},
		{"media/a b/ph\u202eoto?.png", "/view/media/a%20b/ph%E2%80%AEoto%3F.png?dir=desc", "ph\uFFFDoto?.png", "media/a b", "/browse/media/a%20b?sort=name&dir=desc"},
		{"media/ x/<b>.gif", "/view/media/%20x%2F%3Cb%3E.gif?sort=type", "<b>.gif", "media/\u2423x", "/browse/media/%20x"},
	} {
		e.files.regular = []string{c.path}
		rec := e.do(request{login: alice, cookie: cookie, path: c.address})
		body := rec.Body.String()
		link := linkOf(t, body)
		folder, path, _ := strings.Cut(c.path, "/")
		if got, ok := e.links.Verify(link); rec.Code != 200 || !ok || got.Folder != folder || got.Path != path {
			t.Errorf("%s: %d, a link to %q in %s", c.address, rec.Code, got, body)
		}
		for _, want := range []string{
			"<h1>" + html.EscapeString(c.name) + "</h1>",
			`<a class="up" href="` + html.EscapeString(c.back) + `">` + html.EscapeString(c.dir) + "</a>",
			`<p class="notice" id="broken" role="alert" hidden>Your browser cannot show this photo. Loading the page again may help.</p>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %s in %s", c.address, want, body)
			}
		}
		if p := pagecheck.Check(body); len(p) > 0 {
			t.Errorf("%s: page check: %q", c.address, p)
		}
		// Each load has a link of its own (E02-REQ-09).
		if again := linkOf(t, e.do(request{login: alice, cookie: cookie, path: c.address}).Body.String()); again == "" || again == link {
			t.Errorf("%s: the second load has the link %q again", c.address, again)
		}
	}
	if e.files.open != 0 {
		t.Errorf("%d files left open", e.files.open)
	}
}

// TestViewPlayer: every type of video and audio gets the browser's own player,
// and no script but Shelf's (E02-REQ-24, E02-REQ-07).
func TestViewPlayer(t *testing.T) {
	const message = `<p class="notice" id="broken" role="alert" hidden>Your browser cannot play this file. Loading the page again may help.</p>`
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	for exts, want := range map[string]struct{ start, end string }{
		"mp4 m4v mov webm MP4":              {`<video class="player" src="`, `" aria-label="&lt;b&gt;%s" controls playsinline preload="metadata"></video>`},
		"mp3 m4a aac wav flac ogg oga opus": {`<audio class="player" src="`, `" aria-label="&lt;b&gt;%s" controls preload="metadata"></audio>`},
	} {
		for ext := range strings.SplitSeq(exts, " ") {
			e.files.regular = []string{"media/<b>." + ext}
			rec := e.do(request{login: alice, cookie: cookie, path: "/view/media/%3Cb%3E." + ext})
			body := rec.Body.String()
			link := linkOf(t, body)
			if got, ok := e.links.Verify(link); rec.Code != 200 || !ok || got.Folder != "media" || got.Path != "<b>."+ext {
				t.Errorf("%s: %d, a link to %s/%s", ext, rec.Code, got.Folder, got.Path)
			}
			if player := want.start + filesOrigin + "/f/" + link + fmt.Sprintf(want.end, "."+ext); !strings.Contains(body, player) || !strings.Contains(body, message) {
				t.Errorf("%s: no %s, or no message, in %s", ext, player, body)
			}
			if strings.Contains(body, "<img") || strings.Contains(body, "cannot show") {
				t.Errorf("%s: more than a player: %s", ext, body)
			}
			if p := pagecheck.Check(body); len(p) > 0 {
				t.Errorf("%s: page check: %q", ext, p)
			}
			if strings.Count(body, "<script") != 1 || !strings.Contains(body, `<script src="/static/shelf.js" defer></script>`) {
				t.Errorf("%s: a script besides Shelf's own: %s", ext, body)
			}
		}
	}
	if e.files.open != 0 {
		t.Errorf("%d files left open", e.files.open)
	}
}

func TestViewOtherTypes(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	for _, name := range []string{"a.pdf", "film.mkv", "photo.heic", "notes.txt", "page.html", "README"} {
		e.files.regular = []string{"media/" + name}
		rec := e.do(request{login: alice, cookie: cookie, path: "/view/media/" + name})
		if body := rec.Body.String(); rec.Code != 200 || linkOf(t, body) != "" || !strings.Contains(body, "Shelf cannot show this type.") {
			t.Errorf("%s: %d %s", name, rec.Code, body)
		}
	}
}

func TestViewRefused(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, bob)
	e.files.regular = []string{"private/a.jpg", "media/a.jpg"}
	for _, path := range []string{"/view/private/a.jpg", "/view/media/none.jpg", "/view/media/..%2fprivate%2fa.jpg", "/view/none/a.jpg"} {
		rec := e.do(request{login: bob, cookie: cookie, path: path})
		wantErrorPage(t, rec, 404, e.lastID(t))
		linkOf(t, rec.Body.String()) // no files-port address
	}
	if want := []string{"open media/none.jpg"}; !slices.Equal(e.files.calls, want) {
		t.Errorf("fsroot was asked for %q, want %q", e.files.calls, want)
	}
	wantErrorPage(t, e.do(request{login: carol, path: "/view/media/a.jpg"}), 403, e.lastID(t))

	// A fault is a 500, with the cause in the log only.
	e.files.err = errors.New("openat: permission denied")
	rec := e.do(request{login: bob, cookie: cookie, path: "/view/media/secret-name.jpg"})
	id := e.lastID(t)
	wantErrorPage(t, rec, http.StatusInternalServerError, id)
	if strings.Contains(rec.Body.String(), "permission") || !strings.Contains(e.log.String(), fmt.Sprintf(`"msg":"view failed","request_id":%q,"error":"openat: permission denied"`, id)) || strings.Contains(e.log.String(), "secret-name") {
		t.Errorf("want the cause under the request ID, and no path: %s", &e.log)
	}

	// So is a path that no link can hold.
	e.files.err = nil
	long := strings.Repeat("a", 250) + "/"
	long = strings.Repeat(long, 28) + "a.jpg"
	e.files.regular = []string{"media/" + long}
	rec = e.do(request{login: bob, cookie: cookie, path: "/view/media/" + long})
	wantErrorPage(t, rec, http.StatusInternalServerError, e.lastID(t))
	if !strings.Contains(e.log.String(), "too long for a viewing link") || strings.Contains(e.log.String(), "aaaa") {
		t.Errorf("log: %s", &e.log)
	}
}

func TestShown(t *testing.T) {
	const x, s = "\uFFFD", "\u2423"
	for in, want := range map[string]string{
		"plain.jpg": "plain.jpg", "שלום.jpg": "שלום.jpg", "ünï e\u0301.jpg": "ünï e\u0301.jpg", "👩\u200d👧.png": "👩\u200d👧.png", "a  b": "a  b", "": "",
		"photo\u202egpj.exe": "photo" + x + "gpj.exe", "new\nline": "new" + x + "line", "\x00\t\x1f\x7f\u0085": x + x + x + x + x,
		"\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u2066\u2067\u2068\u2069": strings.Repeat(x, 11),
		"   ": s + s + s, " a ": s + "a" + s, "  a b\u00a0\u3000": s + s + "a b" + s + s, " \n ": s + x + s,
		"bad\xff\xfe.jpg": "bad" + x + x + ".jpg", "\xe2\x82": x + x,
	} {
		if got := shown(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := shownPath("a / b/c\n"); got != "a"+s+"/"+s+"b/c"+x {
		t.Errorf("each name in a path is marked: %q", got)
	}
}

// TestMarksEverywhere: a misleading name has the same marks in a listing, a
// search and the detailed view, in names, headings and locations (E02-REQ-08,
// threat I3).
func TestMarksEverywhere(t *testing.T) {
	e := newEnv(t, "")
	cookie := e.signIn(t, alice)
	for raw, c := range map[string]struct{ sent, query, want string }{
		"photo\u202egpj.exe": {"photo%E2%80%AEgpj.exe", "photo", "photo\uFFFDgpj.exe"},
		"  x ":               {"%20%20x%20", "x", "\u2423\u2423x\u2423"},
		"new\nline":          {"new%0Aline", "new", "new\uFFFDline"},
	} {
		// The name is a directory's and that of a file in it.
		e.files.dirs = map[string][]fsroot.Entry{"media/" + raw: {{Name: raw, Kind: fsroot.File}}}
		e.files.regular = []string{"media/" + raw + "/" + raw}
		e.files.found.Matches = []fsroot.Match{{Dir: raw, Name: raw, Kind: fsroot.File}}

		at := c.sent + "/" + c.sent
		link := `<a href="/view/media/` + at + `">` + c.want + "</a>"
		for path, wants := range map[string][]string{
			"/browse/media/" + c.sent:                   {link, "<h1>media/" + c.want + "</h1>", "<title>media/" + c.want + " – Shelf</title>"},
			"/search/media/" + c.sent + "?q=" + c.query: {link, "<h1>Search media/" + c.want + "</h1>", `<a href="/browse/media/` + c.sent + `">media/` + c.want + "</a>"},
			"/view/media/" + at:                         {"<h1>" + c.want + "</h1>", ">media/" + c.want + "</a>", "<title>" + c.want + " – Shelf</title>"},
		} {
			rec := e.do(request{login: alice, cookie: cookie, path: path})
			body := rec.Body.String()
			for _, want := range wants {
				if rec.Code != 200 || !strings.Contains(body, want) {
					t.Errorf("%s: %d, no %s in %s", path, rec.Code, want, body)
				}
			}
			if strings.Contains(body, raw) {
				t.Errorf("%s: the name is on the page as it is: %s", path, body)
			}
		}
	}

	// The configured folder's own name, on every page that shows it.
	const raw, sent, want = "me\u202edia", "me%E2%80%AEdia", "me\uFFFDdia"
	e = newEnv(t, "[[folder]]\nname = \""+raw+"\"\npath = \"/data/marked\"\n[[rules]]\ngroup = \"admins\"\nfolder = \""+raw+"\"\naccess = \"view\"\n")
	cookie = e.signIn(t, alice)
	e.files.regular = []string{raw + "/a.jpg"}
	e.files.found.Matches = []fsroot.Match{{Dir: ".", Name: "a.jpg", Kind: fsroot.File}}
	for path, shows := range map[string][]string{
		"/":                        {`<a href="/browse/` + sent + `">` + want + "</a>"},
		"/browse/" + sent:          {"<h1>" + want + "</h1>", "<title>" + want + " – Shelf</title>"},
		"/search/" + sent + "?q=a": {"<h1>Search " + want + "</h1>", `<a href="/browse/` + sent + `">` + want + "</a>"},
		"/view/" + sent + "/a.jpg": {`href="/browse/` + sent + `">` + want + "</a>"},
	} {
		rec := e.do(request{login: alice, cookie: cookie, path: path})
		body := rec.Body.String()
		for _, x := range shows {
			if rec.Code != 200 || !strings.Contains(body, x) {
				t.Errorf("%s: %d, no %s in %s", path, rec.Code, x, body)
			}
		}
		if strings.Contains(body, raw) {
			t.Errorf("%s: the folder's name is on the page as it is: %s", path, body)
		}
	}

	// The search box keeps what was typed.
	body := e.do(request{login: alice, cookie: cookie, path: "/search/media?q=a%E2%80%AEb"}).Body.String()
	if !strings.Contains(body, "value=\"a\u202eb\"") {
		t.Errorf("the search box changed the query: %s", body)
	}
}
