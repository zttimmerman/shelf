package identity

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// through sends a request with the headers through Filter and returns it as
// the handler saw it.
func through(t *testing.T, peer string, headers http.Header) *http.Request {
	t.Helper()
	var got *http.Request
	h := Filter([]netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")},
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r }))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr, r.Header = peer, headers
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got != r {
		t.Fatal("Filter did not pass on the same request")
	}
	return got
}

func TestFilter(t *testing.T) {
	for peer, trusted := range map[string]bool{
		"127.0.0.1:1000":          true,
		"[::1]:1000":              true,
		"[::ffff:127.0.0.1]:1000": true,
		"127.0.0.2:1000":          false,
		"10.0.0.5:1000":           false,
		"[::1%lo]:1000":           false,
		"127.0.0.1":               false,
		"":                        false,
		"@":                       false,
	} {
		r := through(t, peer, http.Header{
			"Tailscale-User-Login": {"alice"},
			"Tailscale-User-Name":  {"Alice"},
			"Tailscale_user_login": {"alice"},
			"tailscale-user-login": {"alice"},
			"X-Forwarded-For":      {"1.2.3.4"},
			"X-Forwarded-Host":     {"evil.example"},
			"X_forwarded_for":      {"1.2.3.4"},
			"Forwarded":            {"for=1.2.3.4"},
			"Accept":               {"text/html"},
		})
		want := 1
		if trusted {
			want = 9
		}
		if len(r.Header) != want || r.Header.Get("Accept") != "text/html" {
			t.Errorf("peer %q: headers left: %v", peer, r.Header)
		}
		if _, ok := Login(r); ok != trusted {
			t.Errorf("peer %q: login read: %v", peer, ok)
		}
	}
}

func TestLogin(t *testing.T) {
	for _, c := range []struct {
		values []string
		ok     bool
	}{
		{[]string{"alice@example.com"}, true},
		{[]string{"alice@github"}, true},
		{[]string{"=?utf-8?q?zo=C3=AB@example.com?="}, true},
		{nil, false},
		{[]string{""}, false},
		{[]string{" "}, false},
		{[]string{" alice"}, false},
		{[]string{"alice\t"}, false},
		{[]string{"al\x00ice"}, false},
		{[]string{"alice\n"}, false},
		{[]string{"zoë@example.com"}, false},
		{[]string{"\xff"}, false},
		{[]string{"alice", "alice"}, false},
		{[]string{"alice", "bob"}, false},
		{[]string{"", "alice"}, false},
	} {
		r := through(t, "127.0.0.1:1", http.Header{"Tailscale-User-Login": c.values})
		got, ok := Login(r)
		if ok != c.ok || (ok && got != c.values[0]) || (!ok && got != "") {
			t.Errorf("%q: %q, %v", c.values, got, ok)
		}
	}
}

func TestSourceIP(t *testing.T) {
	for _, c := range []struct {
		peer string
		xff  []string
		want string
	}{
		{"127.0.0.1:1", []string{"100.64.0.1"}, "100.64.0.1"},
		{"127.0.0.1:1", []string{"::ffff:100.64.0.1"}, "100.64.0.1"},
		{"127.0.0.1:1", []string{"fd7a:115c:a1e0::1"}, "fd7a:115c:a1e0::1"},
		{"127.0.0.1:1", []string{"fe80::1%<script>"}, "fe80::1"},
		{"127.0.0.1:1", []string{"1.2.3.4, 100.64.0.1"}, "100.64.0.1"},
		{"127.0.0.1:1", []string{"1.2.3.4", "100.64.0.1"}, "100.64.0.1"},
		{"127.0.0.1:1", []string{"<script>"}, "127.0.0.1"},
		{"127.0.0.1:1", []string{""}, "127.0.0.1"},
		{"127.0.0.1:1", nil, "127.0.0.1"},
		{"127.0.0.2:1", []string{"1.2.3.4"}, "127.0.0.2"},
		{"127.0.0.2:1", nil, "127.0.0.2"},
	} {
		h := http.Header{}
		if c.xff != nil {
			h["X-Forwarded-For"] = c.xff
		}
		if got := SourceIP(through(t, c.peer, h)); got != c.want {
			t.Errorf("peer %s, X-Forwarded-For %q: %s, want %s", c.peer, c.xff, got, c.want)
		}
	}
}
