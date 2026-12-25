package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/config"
)

const issued = "abc123"

func parse(t *testing.T, extra string) *config.Config {
	t.Helper()
	c, err := config.Parse(strings.NewReader("host = \"shelf.example.ts.net\"\nauth_mode = \"tailscale\"\n" +
		"trusted_proxies = [\"127.0.0.1\"]\nfiles_port = 8443\n" + extra))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRouteAudit(t *testing.T) {
	g := Routes(Options{AppOrigin: "https://x"})
	for _, err := range g.Audit() {
		t.Error(err)
	}
	if len(g.Routes()) == 0 {
		t.Error("the app registry is empty, so the audit checks nothing")
	}
}

func TestAppRoutesAndHeaders(t *testing.T) {
	for _, extra := range []string{"", "app_port = 9443\n"} {
		c := parse(t, extra)
		h, err := Handler(Options{AppOrigin: c.AppOrigin(), FilesOrigin: c.FilesOrigin()})
		if err != nil {
			t.Fatal(err)
		}
		const csp = "default-src 'self'; script-src 'self'; style-src 'self'; " +
			"img-src 'self' https://shelf.example.ts.net:8443; media-src 'self' https://shelf.example.ts.net:8443; " +
			"object-src 'none'; frame-ancestors 'none'; base-uri 'none'"
		for _, r := range []struct {
			method, path string
			status       int
		}{
			{"GET", "/healthz", 200},
			{"HEAD", "/healthz", 200},
			{"GET", "/static/htmx.min.js", 200},
			{"GET", "/static/none.js", 404},
			{"GET", "/static/a/b.js", 404},
			{"POST", "/healthz", 405},
			{"GET", "/", 404},
			{"GET", "//healthz", 404},
		} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(r.method, r.path, nil))
			if rec.Code != r.status {
				t.Errorf("%s %s: %d, want %d", r.method, r.path, rec.Code, r.status)
			}
			if got := rec.Header().Values("Content-Security-Policy"); len(got) != 1 || got[0] != csp {
				t.Errorf("%s %s: CSP %q", r.method, r.path, got)
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("%s %s: X-Content-Type-Options %q", r.method, r.path, got)
			}
		}
	}
}

// changeRoute returns an app handler with one test-only change route, and
// whether its handler ran.
func changeRoute(t *testing.T, c *config.Config, tok TokenFunc) (http.Handler, *bool) {
	t.Helper()
	ran := new(bool)
	g := authz.NewApp(authz.Options{
		Authorize: func(_ authz.Access, next http.Handler) http.Handler { return next },
		CSRF:      CSRF(c.AppOrigin(), tok),
	})
	g.Add(authz.Route{Method: "POST", Pattern: "/test", Access: authz.Modify, Change: true,
		Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { *ran = true })})
	h, err := g.Handler()
	if err != nil {
		t.Fatal(err)
	}
	return h, ran
}

func post(h http.Handler, origins, tokens []string) int {
	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	req.Header["Origin"] = origins
	req.Header[http.CanonicalHeaderKey(CSRFHeader)] = tokens
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestCSRFToken(t *testing.T) {
	c := parse(t, "")
	good := func(*http.Request) string { return issued }
	none := func(*http.Request) string { return "" }
	for _, x := range []struct {
		name     string
		expected TokenFunc
		sent     []string
		ok       bool
	}{
		{"right token", good, []string{issued}, true},
		{"no token", good, nil, false},
		{"empty token", good, []string{""}, false},
		{"wrong token", good, []string{"other"}, false},
		{"longer token", good, []string{issued + "x"}, false},
		{"two tokens", good, []string{issued, issued}, false},
		{"no session token, none sent", none, nil, false},
		{"no session token, empty sent", none, []string{""}, false},
		{"no lookup", nil, []string{issued}, false},
	} {
		h, ran := changeRoute(t, c, x.expected)
		code := post(h, []string{c.AppOrigin()}, x.sent)
		if x.ok != *ran || (code == 200) != x.ok || (!x.ok && code != 403) {
			t.Errorf("%s: status %d, handler ran %v", x.name, code, *ran)
		}
	}
}

func TestOriginCheckUsesAppPort(t *testing.T) {
	const host = "https://shelf.example.ts.net"
	for extra, want := range map[string]map[string]bool{
		"app_port = 9443\n": {host + ":9443": true, host: false, host + ":443": false, host + ":8443": false},
		"":                  {host: true, host + ":9443": false, host + ":8443": false},
	} {
		c := parse(t, extra)
		appOrigin := c.AppOrigin()
		cases := [][]string{
			nil, {""}, {"null"}, {appOrigin, appOrigin}, {appOrigin, "https://evil.example"},
			{strings.Replace(appOrigin, "https", "http", 1)},
			{strings.Replace(appOrigin, "shelf.", "evil.", 1)},
			{appOrigin + "/"}, {appOrigin + ".evil.example"},
		}
		for o := range want {
			cases = append(cases, []string{o})
		}
		for _, origins := range cases {
			h, ran := changeRoute(t, c, func(*http.Request) string { return issued })
			code := post(h, origins, []string{issued})
			ok := len(origins) == 1 && want[origins[0]]
			if *ran != ok || (ok && code != 200) || (!ok && code != 403) {
				t.Errorf("app origin %s, Origin %q: status %d, handler ran %v", appOrigin, origins, code, *ran)
			}
		}
	}
}
