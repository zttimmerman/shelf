package authz

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

func pass(next http.Handler) http.Handler            { return next }
func allow(_ Access, next http.Handler) http.Handler { return next }
func status(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestAuditReportsBadRoutes(t *testing.T) {
	app := func() *Registry { return NewApp(Options{CSRF: pass}) }
	noCSRF := func() *Registry { return NewApp(Options{}) }
	files := func() *Registry { return NewFiles(nil) }
	cases := []struct {
		name  string
		reg   func() *Registry
		route Route
		want  string // "" means the route is fine
	}{
		{"good app route", app, Route{"GET", "/browse/{folder}/{path...}", View, false, okHandler}, ""},
		{"good change route", app, Route{"POST", "/x", Modify, true, okHandler}, ""},
		{"good files route", files, Route{"GET", "/f/{link}", ViewingLink, false, okHandler}, ""},
		{"good public route", noCSRF, Route{"GET", "/healthz", Public, false, okHandler}, ""},

		{"no access", app, Route{"GET", "/x", "", false, okHandler}, "declares no access"},
		{"unknown access", app, Route{"GET", "/x", "admin", false, okHandler}, "unknown access name"},
		{"public, not allowlisted", app, Route{"GET", "/x", Public, false, okHandler}, "allowlist"},
		{"files route, no access", files, Route{"GET", "/f/{link}", "", false, okHandler}, "declares no access"},
		{"files route, signed in", files, Route{"GET", "/f/{link}", SignedIn, false, okHandler}, "must need a viewing link"},
		{"files route, public", files, Route{"GET", "/healthz", Public, false, okHandler}, "must need a viewing link"},
		{"viewing link on the app", app, Route{"GET", "/x", ViewingLink, false, okHandler}, "only for the files listener"},
		{"change on GET", app, Route{"GET", "/x", Modify, true, okHandler}, "must be POST"},
		{"change on HEAD", app, Route{"HEAD", "/x", Modify, true, okHandler}, "must be POST"},
		{"POST not marked", app, Route{"POST", "/x", Modify, false, okHandler}, "marked as a change"},
		{"change without CSRF guard", noCSRF, Route{"POST", "/x", Modify, true, okHandler}, "no CSRF guard"},
		{"change on the files listener", files, Route{"POST", "/x", ViewingLink, true, okHandler}, "no CSRF guard"},
		{"other method", app, Route{"DELETE", "/x", Modify, true, okHandler}, "method must be"},
		{"every method", app, Route{"", "/x", View, false, okHandler}, "method must be"},
		{"no handler", app, Route{"GET", "/x", View, false, nil}, "no handler"},
		{"host in pattern", app, Route{"GET", "evil.example/x", View, false, okHandler}, "start with /"},
		{"subtree pattern", app, Route{"GET", "/", View, false, okHandler}, "subtree"},
		{"broken pattern", app, Route{"GET", "/{", View, false, okHandler}, "invalid pattern"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := c.reg()
			g.Add(c.route)
			errs := g.Audit()
			_, err := g.Handler()
			if c.want == "" {
				if len(errs) != 0 || err != nil {
					t.Fatalf("audit %v, handler %v", errs, err)
				}
				return
			}
			found := false
			for _, e := range errs {
				found = found || strings.Contains(e.Error(), c.want)
			}
			if !found {
				t.Errorf("audit %v lacks %q", errs, c.want)
			}
			if err == nil {
				t.Error("Handler served a route that fails the audit")
			}
		})
	}
}

// TestPublicPatterns writes the public allowlist out, so that a new public
// pattern takes a change here too. INV-03 names the only routes that may join.
func TestPublicPatterns(t *testing.T) {
	if want := []string{"/healthz", "/static/{name}"}; !slices.Equal(publicPatterns, want) {
		t.Errorf("public patterns %q, want %q", publicPatterns, want)
	}
}

func TestAuditReportsConflicts(t *testing.T) {
	g := NewApp(Options{})
	g.Add(Route{"GET", "/x/{a}", View, false, okHandler})
	g.Add(Route{"GET", "/x/{b}", View, false, okHandler})
	if len(g.Audit()) != 1 {
		t.Errorf("audit = %v, want one conflict", g.Audit())
	}
}

func TestReadOnlyLeavesOutChangeRoutes(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		g := NewApp(Options{ReadOnly: readOnly, CSRF: pass, Authorize: allow})
		g.Add(Route{"GET", "/healthz", Public, false, okHandler})
		g.Add(Route{"POST", "/change", Modify, true, okHandler})
		h, err := g.Handler()
		if err != nil {
			t.Fatal(err)
		}
		wantRoutes, wantStatus := 2, http.StatusNoContent
		if readOnly {
			wantRoutes, wantStatus = 1, http.StatusNotFound
		}
		if n := len(g.Routes()); n != wantRoutes {
			t.Errorf("read_only %v: %d routes, want %d", readOnly, n, wantRoutes)
		}
		if rec := status(t, h, "POST", "/change"); rec.Code != wantStatus {
			t.Errorf("read_only %v: POST /change is %d, want %d", readOnly, rec.Code, wantStatus)
		}
	}
}

// TestNoAuthorizerRefuses covers routes that need sign-in before sign-in
// exists.
func TestNoAuthorizerRefuses(t *testing.T) {
	for _, a := range []Access{SignedIn, View, Modify} {
		g := NewApp(Options{CSRF: pass})
		g.Add(Route{"GET", "/x", a, false, okHandler})
		h, err := g.Handler()
		if err != nil {
			t.Fatal(err)
		}
		if rec := status(t, h, "GET", "/x"); rec.Code != http.StatusForbidden {
			t.Errorf("app route needing %s: %d, want 403", a, rec.Code)
		}
	}
	g := NewFiles(nil)
	g.Add(Route{"GET", "/f/{link}", ViewingLink, false, okHandler})
	h, err := g.Handler()
	if err != nil {
		t.Fatal(err)
	}
	if rec := status(t, h, "GET", "/f/x"); rec.Code != http.StatusNotFound {
		t.Errorf("files route: %d, want 404", rec.Code)
	}
	if rec := status(t, h, "POST", "/f/x"); rec.Code != http.StatusNotFound {
		t.Errorf("files route, wrong method: %d, want 404", rec.Code)
	}
}

// TestAuthorizerRunsBeforeCSRF: the guard needs the session the authorizer
// finds.
func TestAuthorizerRunsBeforeCSRF(t *testing.T) {
	var order []string
	g := NewApp(Options{
		Authorize: func(a Access, next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, "authorize "+string(a))
				next.ServeHTTP(w, r)
			})
		},
		CSRF: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, "csrf")
				next.ServeHTTP(w, r)
			})
		},
	})
	g.Add(Route{"POST", "/x", Modify, true, okHandler})
	h, err := g.Handler()
	if err != nil {
		t.Fatal(err)
	}
	if rec := status(t, h, "POST", "/x"); rec.Code != http.StatusNoContent || strings.Join(order, ",") != "authorize modify,csrf" {
		t.Errorf("status %d, order %v", rec.Code, order)
	}
}

func TestHandlerNeverRedirects(t *testing.T) {
	g := NewApp(Options{Authorize: allow})
	g.Add(Route{"GET", "/b/{folder}/{path...}", View, false, okHandler})
	g.Add(Route{"GET", "/x", View, false, okHandler})
	h, err := g.Handler()
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]int{
		"/x":              204,
		"/b/media/":       204,
		"/b/media/a%2Fb":  204,
		"/b/media/a%20b":  204,
		"//x":             404,
		"/./x":            404,
		"/a/../x":         404,
		"/a/%2e%2e/x":     404,
		"/b/media/%2Fetc": 404,
		"/b/media//x":     404,
		"/b/media":        404, // ServeMux would redirect to /b/media/
	} {
		if rec := status(t, h, "GET", target); rec.Code != want || rec.Header().Get("Location") != "" {
			t.Errorf("GET %s: %d (Location %q), want %d", target, rec.Code, rec.Header().Get("Location"), want)
		}
	}
}

// TestUnmatchedAnswers wants reqlog.Error for the app listener's 404 and 405,
// and one fixed 404 for the files listener's.
func TestUnmatchedAnswers(t *testing.T) {
	app := NewApp(Options{CSRF: pass, Authorize: allow})
	app.Add(Route{"GET", "/x", View, false, okHandler})
	app.Add(Route{"GET", "/both", View, false, okHandler})
	app.Add(Route{"POST", "/both", Modify, true, okHandler})
	files := NewFiles(allow)
	files.Add(Route{"GET", "/x", ViewingLink, false, okHandler})
	for _, c := range []struct {
		reg            *Registry
		method, target string
		status         int
		allow, body    string
	}{
		{app, "GET", "/none", 404, "", "Not Found\nRequest ID: \n"},
		{app, "GET", "//x", 404, "", "Not Found\nRequest ID: \n"},
		{app, "POST", "/x", 405, "GET, HEAD", "Method Not Allowed\nRequest ID: \n"},
		{app, "PUT", "/both", 405, "GET, HEAD, POST", "Method Not Allowed\nRequest ID: \n"},
		{files, "GET", "/none", 404, "", "404 page not found\n"},
		{files, "GET", "//x", 404, "", "404 page not found\n"},
		{files, "POST", "/x", 404, "", "404 page not found\n"},
	} {
		h, err := c.reg.Handler()
		if err != nil {
			t.Fatal(err)
		}
		rec := status(t, h, c.method, c.target)
		if rec.Code != c.status || rec.Header().Get("Allow") != c.allow || rec.Body.String() != c.body {
			t.Errorf("%s %s: %d, Allow %q, %q", c.method, c.target, rec.Code, rec.Header().Get("Allow"), rec.Body)
		}
	}
}
