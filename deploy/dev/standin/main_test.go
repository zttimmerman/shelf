package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func addrs(cidrs ...string) func() ([]net.Addr, error) {
	return func() ([]net.Addr, error) {
		var out []net.Addr
		for _, c := range cidrs {
			ip, n, err := net.ParseCIDR(c)
			if err != nil {
				return nil, err
			}
			out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
		}
		return out, nil
	}
}

func TestLoadDefaults(t *testing.T) {
	s, err := load(env(map[string]string{"STANDIN_LOGIN": "alice@example.com"}), addrs("127.0.0.1/8", "::1/128", "172.18.0.2/16", "fe80::1/64"))
	if err != nil {
		t.Fatal(err)
	}
	want := settings{
		login: "alice@example.com", bind: netip.MustParseAddr("172.18.0.2"),
		appPort: 443, filesPort: 8443,
		appBackend: "127.0.0.2:8080", filesBackend: "127.0.0.2:8443",
	}
	if s != want {
		t.Errorf("got %+v, want %+v", s, want)
	}
}

// TestRefusesBadSettings runs the whole start with each bad setting: it must
// fail naming the setting, with no listener opened.
func TestRefusesBadSettings(t *testing.T) {
	one := addrs("127.0.0.1/8", "172.18.0.2/16")
	for _, c := range []struct {
		key, value string
		addrs      func() ([]net.Addr, error)
	}{
		{"STANDIN_LOGIN", "", one},
		{"STANDIN_LOGIN", "  ", one},
		{"STANDIN_LOGIN", "\xff", one},
		{"STANDIN_NAME", "\xff", one},
		{"STANDIN_APP_BACKEND", "10.0.0.5:8080", one},
		{"STANDIN_APP_BACKEND", "localhost:8080", one},
		{"STANDIN_APP_BACKEND", "127.0.0.1:8080", one}, // tailscaled forwards there
		{"STANDIN_APP_BACKEND", "127.0.0.2", one},
		{"STANDIN_APP_BACKEND", "127.0.0.2:0", one},
		{"STANDIN_FILES_BACKEND", "10.0.0.5:8080", one},
		{"STANDIN_FILES_BACKEND", "localhost:8080", one},
		{"STANDIN_FILES_BACKEND", "127.0.0.1:8443", one},
		{"STANDIN_BIND", "127.0.0.1", one},
		{"STANDIN_BIND", "127.0.0.2", one},
		{"STANDIN_BIND", "::1", one},
		{"STANDIN_BIND", "::ffff:127.0.0.1", one},
		{"STANDIN_BIND", "0.0.0.0", one},
		{"STANDIN_BIND", "::", one},
		{"STANDIN_BIND", "localhost", one},
		{"STANDIN_BIND", "", addrs("127.0.0.1/8", "fd00::2/64")},
		{"STANDIN_BIND", "", addrs("172.18.0.2/16", "172.19.0.2/16")},
		{"STANDIN_APP_PORT", "0", one},
		{"STANDIN_APP_PORT", "https", one},
		{"STANDIN_APP_PORT", "8443", one}, // the files port
		{"STANDIN_FILES_PORT", "65536", one},
	} {
		t.Run(c.key+"="+c.value, func(t *testing.T) {
			m := map[string]string{"STANDIN_LOGIN": "alice@example.com"}
			m[c.key] = c.value
			var out bytes.Buffer
			err := run(t.Context(), &out, env(m), c.addrs, func(_, _ net.Addr) { t.Error("listening") })
			if err == nil || !strings.Contains(err.Error(), c.key) {
				t.Errorf("error %v, want one naming %s", err, c.key)
			}
			if out.Len() != 0 {
				t.Errorf("printed %q", out.String())
			}
		})
	}
}

// ownAddr is this machine's first non-loopback IPv4 address, the kind the
// stand-in listens on.
func ownAddr(t *testing.T) netip.Addr {
	t.Helper()
	all, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range all {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLoopback() {
			return p.Addr()
		}
	}
	t.Fatal("this test needs a non-loopback IPv4 address")
	return netip.Addr{}
}

// start runs the stand-in on free ports until the test ends, and returns the
// two public addresses and its output so far.
func start(t *testing.T, s settings) (app, files, out string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	s.bind = ownAddr(t)
	var buf bytes.Buffer
	got := make(chan [3]string, 1)
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, &buf, s, func(a, f net.Addr) { got <- [3]string{a.String(), f.String(), buf.String()} })
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	select {
	case v := <-got:
		return v[0], v[1], v[2]
	case err := <-done:
		done <- err
		t.Fatal(err)
	case <-time.After(10 * time.Second):
		t.Fatal("the stand-in did not start")
	}
	return "", "", ""
}

// seen is one request as the backend got it.
type seen struct {
	host, peer string
	header     http.Header
	trailer    http.Header
}

// echo is a backend on 127.0.0.2, where Shelf listens.
func echo(t *testing.T) (addr string, got chan seen) {
	t.Helper()
	got = make(chan seen, 1)
	ln, err := net.Listen("tcp4", "127.0.0.2:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // trailers follow the body
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		got <- seen{r.Host, peer, r.Header.Clone(), r.Trailer.Clone()}
	}))
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String(), got
}

func client(t *testing.T, http2 bool) *http.Client {
	t.Helper()
	tr := &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true}, // #nosec G402 -- the stand-in's certificate is self-signed
		ForceAttemptHTTP2: http2,
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

// spellings gives name in usual, lower, upper and mixed case, with "-", "_"
// and one of each.
func spellings(name string) []string {
	mixed := []byte(strings.ToLower(name))
	for i := 1; i < len(mixed); i += 2 {
		mixed[i] = strings.ToUpper(string(mixed[i]))[0]
	}
	var out []string
	for _, s := range []string{name, strings.ToLower(name), strings.ToUpper(name), string(mixed)} {
		out = append(out, s, strings.ReplaceAll(s, "-", "_"), strings.Replace(s, "-", "_", 1))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// TestForgedHeaders is the S1 negative test: whatever a client sends, the
// backend sees only the stand-in's own identity and forwarding headers.
func TestForgedHeaders(t *testing.T) {
	forgeable := []string{
		"Tailscale-User-Login", "Tailscale-User-Name", "Tailscale-User-Profile-Pic",
		"Tailscale-Funnel-Request", "Tailscale-Headers-Info", "Tailscale-App-Capabilities",
		"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
		"X-Forwarded-Port", "X-Forwarded-Server",
	}
	const evil = "mallory@example.com"
	backendAddr, got := echo(t)
	app, files, _ := start(t, settings{
		login: "alice@example.com", name: "Zoë Example",
		appBackend: backendAddr, filesBackend: backendAddr,
	})

	for _, c := range []struct {
		name, addr string
		http2      bool
		connection bool // also name every header in Connection
		trailer    bool // also send the headers as trailers
	}{
		{name: "app, HTTP/1.1", addr: app},
		{name: "app, HTTP/2", addr: app, http2: true},
		{name: "files, HTTP/1.1", addr: files},
		{name: "named in Connection", addr: app, connection: true},
		{name: "in trailers", addr: app, trailer: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var body io.Reader
			if c.trailer {
				body = io.MultiReader(strings.NewReader("x")) // unknown length: chunked
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://"+c.addr+"/x", body)
			if err != nil {
				t.Fatal(err)
			}
			req.Header["X-Kept"] = []string{"yes"}
			for _, name := range forgeable {
				for _, s := range spellings(name) {
					req.Header[s] = []string{evil}
				}
			}
			if c.connection {
				req.Header["Connection"] = []string{strings.Join(slices.Sorted(maps.Keys(req.Header)), ", ")}
			}
			if c.trailer {
				req.Trailer = http.Header{"Tailscale-User-Login": {evil}, "X-Forwarded-For": {evil}}
			}
			resp, err := client(t, c.http2).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || (resp.ProtoMajor == 2) != c.http2 {
				t.Fatalf("got %s %s", resp.Proto, resp.Status)
			}

			r := <-got
			if r.peer != "127.0.0.1" {
				t.Errorf("backend peer %s, want 127.0.0.1", r.peer)
			}
			want := map[string]string{
				"Tailscale-User-Login":   "alice@example.com",
				"Tailscale-User-Name":    "=?utf-8?q?Zo=C3=AB_Example?=",
				"Tailscale-Headers-Info": "https://tailscale.com/s/serve-headers",
				"X-Forwarded-For":        ownAddr(t).String(),
				"X-Forwarded-Host":       c.addr,
				"X-Forwarded-Proto":      "https",
			}
			for k, v := range want {
				if vs := r.header[k]; len(vs) != 1 || vs[0] != v {
					t.Errorf("%s: got %q, want %q", k, vs, v)
				}
			}
			for k, vs := range r.header {
				norm := strings.ToLower(strings.ReplaceAll(k, "_", "-"))
				if _, ok := want[k]; !ok && (strings.Contains(norm, "forwarded") || strings.Contains(norm, "tailscale")) {
					t.Errorf("backend got %s: %q", k, vs)
				}
				if slices.Contains(vs, evil) {
					t.Errorf("a forged value reached the backend in %s", k)
				}
			}
			for k, vs := range r.trailer {
				if len(vs) > 0 {
					t.Errorf("backend got trailer %s: %q", k, vs)
				}
			}
			if !c.connection && r.header.Get("X-Kept") != "yes" {
				t.Error("an ordinary header was lost")
			}
		})
	}
}

func TestHostKept(t *testing.T) {
	backendAddr, got := echo(t)
	app, _, _ := start(t, settings{login: "alice@example.com", appBackend: backendAddr, filesBackend: backendAddr})
	for _, host := range []string{"localhost", "localhost:9443"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+app+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := client(t, false).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if r := <-got; r.host != host || r.header.Get("X-Forwarded-Host") != host {
			t.Errorf("backend got Host %q and X-Forwarded-Host %q, want %q", r.host, r.header.Get("X-Forwarded-Host"), host)
		}
	}
}

// TestStart checks the marker, and that both ports serve HTTPS for localhost
// with one certificate, new at each start.
func TestStart(t *testing.T) {
	backendAddr, _ := echo(t)
	s := settings{login: "alice@example.com", appBackend: backendAddr, filesBackend: backendAddr}
	cert := func(addr string) []byte {
		d := tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}} // #nosec G402 -- the certificate is checked below
		conn, err := d.DialContext(t.Context(), "tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		c := conn.(*tls.Conn).ConnectionState().PeerCertificates[0]
		if err := c.VerifyHostname("localhost"); err != nil {
			t.Error(err)
		}
		return c.Raw
	}
	var certs [2][]byte
	for i := range certs {
		app, files, out := start(t, s)
		if !strings.HasPrefix(out, "SHELF-DEV-IDENTITY-STAND-IN-NOT-FOR-PRODUCTION\n") {
			t.Errorf("output %q does not start with the marker", out)
		}
		certs[i] = cert(app)
		if !bytes.Equal(certs[i], cert(files)) {
			t.Error("the two ports have different certificates")
		}
	}
	if bytes.Equal(certs[0], certs[1]) {
		t.Error("two starts used the same certificate")
	}
}
