package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/zttimmerman/shelf/web/pagecheck"
)

// The two indicator rules from the htmx pin ADR.
var indicatorRules = []string{
	`.htmx-indicator{opacity:0;visibility:hidden}`,
	`.htmx-request .htmx-indicator,.htmx-request.htmx-indicator{opacity:1;visibility:visible;transition:opacity 200ms ease-in}`,
}

// samples are the data each page is checked with. The names try to break out of
// every place a page puts them.
var samples = map[string][]any{
	PageHome: {
		HomeData{Login: "alice@example.com"},
		HomeData{Login: evil, Folders: []FolderLink{{Name: "media", Path: "/browse/media"}, {Name: evil, Path: "/browse/" + evil}, {Name: evil, Path: "javascript:alert(1)"}}},
	},
	PageFolder: {FolderData{Name: "media"}, FolderData{
		Name: evil, Path: evil, Up: "/browse/" + evil,
		Search:  SearchForm{Action: "javascript:alert(1)", Query: evil},
		Notices: []string{evil},
		Columns: []Column{{Name: evil, Path: "javascript:alert(1)", Sorted: evil}, {Name: evil}},
		Grid:    true,
		Layouts: []Layout{{Name: evil, Path: "javascript:alert(1)", Current: true}, {Name: evil, Path: "/browse/" + evil}},
		Entries: []Entry{
			{Name: evil, Path: "/browse/" + evil, Kind: evil, Size: evil, Time: evil, TimeText: evil, Placeholder: evil, Thumb: "https://files.example/f/" + evil},
			{Name: evil, Thumb: "javascript:alert(1)"},
			{Name: evil, Path: "javascript:alert(1)"}, {Name: `<img src=x onerror=alert(1)>.jpg`},
		},
	}},
	PageSearch: {SearchData{Name: "media"}, SearchData{Name: "media", Search: SearchForm{Query: evil}}, SearchData{
		Name: evil, Path: evil, Browse: "/browse/" + evil, Notices: []string{evil},
		Search: SearchForm{Action: "/search/" + evil, Query: evil},
		Results: []Result{
			{Name: evil, Path: "/browse/" + evil, Kind: evil, Dir: evil, DirPath: "/browse/" + evil, Placeholder: evil, Thumb: "https://files.example/f/" + evil},
			{Name: evil, Thumb: "javascript:alert(1)"},
			{Name: evil, Path: "javascript:alert(1)", Dir: evil, DirPath: "javascript:alert(1)"}, {Name: evil, Dir: evil},
		},
	}},
	PageView: {ViewData{Name: "a.pdf", Dir: "media", DirPath: "/browse/media"},
		ViewData{Name: evil, Dir: evil, DirPath: "/browse/" + evil, Picture: "https://files.example/f/" + evil},
		ViewData{Name: evil, Video: "https://files.example/f/" + evil}, ViewData{Name: evil, Audio: "https://files.example/f/" + evil},
		ViewData{Name: evil, Video: "javascript:alert(1)"}, ViewData{Name: evil, Audio: "javascript:alert(1)"},
		ViewData{Name: evil, DirPath: "javascript:alert(1)", Picture: "javascript:alert(1)"},
	},
	PageError: {ErrorData{Status: "Not Found", RequestID: "ABC"}, ErrorData{Status: evil, RequestID: evil}},
}

const evil = `"'></title><script>alert(1)</script><p onclick=x`

func renderPage(t *testing.T, name string, data any) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := RenderPage(rec, http.StatusTeapot, name, data); err != nil {
		t.Fatalf("render %s: %v", name, err)
	}
	return rec
}

func TestEveryPagePassesPageCheck(t *testing.T) {
	names := Pages()
	if len(names) == 0 {
		t.Fatal("no pages, so this checks nothing")
	}
	for _, name := range names {
		if len(samples[name]) == 0 {
			t.Errorf("page %s has no sample data", name)
		}
		for _, data := range samples[name] {
			rec := renderPage(t, name, data)
			html := rec.Body.String()
			if p := pagecheck.Check(html); len(p) != 0 {
				t.Errorf("page %s: %q\n%s", name, p, html)
			}
			if want := `<link rel="stylesheet" href="/static/shelf.css">`; !strings.Contains(html, want) {
				t.Errorf("page %s lacks %s", name, want)
			}
			scripts := []string{`<script src="/static/htmx.min.js">`, `<script src="/static/shelf.js" defer>`}
			if name == PageView {
				scripts = scripts[1:] // no script but Shelf's own (E02-REQ-24)
			}
			if got := regexp.MustCompile(`<script [^>]*>`).FindAllString(html, -1); !slices.Equal(got, scripts) {
				t.Errorf("page %s has the scripts %q, want %q", name, got, scripts)
			}
			if rec.Code != http.StatusTeapot || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" || rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("page %s: %d %v", name, rec.Code, rec.Header())
			}
		}
	}
}

// TestRenderPageFails wants an error and nothing sent.
func TestRenderPageFails(t *testing.T) {
	for name, data := range map[string]any{"no-such-page": nil, PageHome: ErrorData{}} {
		rec := httptest.NewRecorder()
		if err := RenderPage(rec, http.StatusTeapot, name, data); err == nil {
			t.Errorf("RenderPage of %s returned no error", name)
		}
		if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
			t.Errorf("RenderPage of %s sent something before it failed", name)
		}
	}
}

func TestStaticHandler(t *testing.T) {
	h := StaticHandler()
	js, _ := staticFS.ReadFile("static/htmx.min.js")
	css, _ := staticFS.ReadFile("static/shelf.css")
	own, _ := staticFS.ReadFile("static/shelf.js")

	ok := []struct {
		method, path, ctype string
		body                []byte
	}{
		{http.MethodGet, "/static/htmx.min.js", "text/javascript; charset=utf-8", js},
		{http.MethodGet, "/static/shelf.css", "text/css; charset=utf-8", css},
		{http.MethodGet, "/static/shelf.js", "text/javascript; charset=utf-8", own},
		{http.MethodHead, "/static/htmx.min.js", "text/javascript; charset=utf-8", nil},
	}
	for _, c := range ok {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s: status %d, want 200", c.method, c.path, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != c.ctype {
			t.Errorf("%s %s: Content-Type %q, want %q", c.method, c.path, got, c.ctype)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s %s: X-Content-Type-Options %q, want nosniff", c.method, c.path, got)
		}
		if !bytes.Equal(rec.Body.Bytes(), c.body) {
			t.Errorf("%s %s: body differs from the embedded file", c.method, c.path)
		}
	}

	for _, rule := range indicatorRules {
		if !bytes.Contains(css, []byte(rule)) {
			t.Errorf("shelf.css lacks the indicator rule %s", rule)
		}
	}

	bad := []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/static/nope.js", http.StatusNotFound},
		{http.MethodGet, "/static/", http.StatusNotFound},
		{http.MethodGet, "/static/../x", http.StatusNotFound},
		{http.MethodGet, "/static/%2e%2e/x", http.StatusNotFound},
		{http.MethodGet, "/static/./htmx.min.js", http.StatusNotFound},
		{http.MethodGet, "/static//htmx.min.js", http.StatusNotFound},
		{http.MethodGet, "/static/HTMX.MIN.JS", http.StatusNotFound},
		{http.MethodGet, "/htmx.min.js", http.StatusNotFound},
		{http.MethodGet, "/static/templates/base.html", http.StatusNotFound},
		{http.MethodPost, "/static/htmx.min.js", http.StatusMethodNotAllowed},
		{http.MethodPut, "/static/shelf.css", http.StatusMethodNotAllowed},
		{http.MethodDelete, "/static/nope.js", http.StatusMethodNotAllowed},
	}
	for _, c := range bad {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.status {
			t.Errorf("%s %s: status %d, want %d", c.method, c.path, rec.Code, c.status)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s %s: X-Content-Type-Options %q, want nosniff", c.method, c.path, got)
		}
		if c.status == http.StatusMethodNotAllowed && rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s %s: Allow %q, want GET, HEAD", c.method, c.path, rec.Header().Get("Allow"))
		}
	}
}

func TestStaticTypesCoverEveryEmbeddedFile(t *testing.T) {
	if len(staticFiles) < 3 {
		t.Fatalf("expected htmx.min.js, shelf.js and shelf.css, got %d static files", len(staticFiles))
	}
	for name, f := range staticFiles {
		if f.contentType == "" {
			t.Errorf("static/%s has no content type", name)
		}
	}
}
