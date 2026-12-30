package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/config"
	"github.com/zttimmerman/shelf/internal/content"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/viewlink"
)

// sample is the AD-3 config plus the required keys. %s is the folder's
// directory.
const sample = `
host = "shelf.example.ts.net"
auth_mode = "tailscale"
trusted_proxies = ["127.0.0.1"]
files_port = 8443

[groups]
admins = ["alice@example.com"]
family = ["bob@example.com"]

[[folder]]
name = "media"
path = "%s"

[[rules]]
group  = "admins"
folder = "media"
access = "modify"

[[rules]]
group  = "family"
folder = "media"
access = "view"
`

// syncBuffer is a log sink that two goroutines may use.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// parsed is a loader for toml. It moves the listeners to free ports, so tests
// can run side by side.
func parsed(toml string, warnings ...config.Problem) loader {
	return func() (*config.Config, []config.Problem, error) {
		c, err := config.Parse(strings.NewReader(toml))
		if err != nil {
			return nil, nil, err
		}
		c.AppListenPort, c.FilesListenPort = 0, 0
		return c, warnings, nil
	}
}

type running struct {
	app, files net.Addr
	log        *syncBuffer
	stop       func() error // stops Shelf and returns run's error
}

// unrestricted stands in for Landlock, which would bind the test process too.
func unrestricted(*fsroot.Roots) error { return nil }

// dirExists reports whether dir can be opened. Lint bans package os's calls in
// this package.
func dirExists(t *testing.T, dir string) bool {
	t.Helper()
	other := t.TempDir()
	r, problems := fsroot.Open(filepath.Join(other, "shelf.toml"), other, []fsroot.Folder{{Path: dir}})
	if len(problems) > 0 {
		return false
	}
	_ = r.Close()
	return true
}

func start(t *testing.T, load loader) *running {
	t.Helper()
	return startIn(t, load, t.TempDir())
}

// startIn starts Shelf on the given state directory.
func startIn(t *testing.T, load loader, state string) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{log: &syncBuffer{}}
	at := paths{config: filepath.Join(t.TempDir(), "shelf.toml"), state: state}
	ready, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- run(ctx, reqlog.New(r.log), load, at, unrestricted, func(app, files net.Addr) {
			r.app, r.files = app, files
			close(ready)
		})
	}()
	r.stop = sync.OnceValue(func() error {
		cancel()
		return <-done
	})
	select {
	case <-ready:
	case err := <-done:
		cancel()
		t.Fatalf("did not start: %v\n%s", err, r.log)
	}
	t.Cleanup(func() { _ = r.stop() })
	return r
}

func logLines(t *testing.T, log string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for l := range strings.Lines(log) {
		m := map[string]any{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not a JSON line: %q", l)
		}
		out = append(out, m)
	}
	return out
}

// raw sends text on a new connection and returns the parsed response.
func raw(t *testing.T, addr net.Addr, text string) (int, http.Header, string) {
	t.Helper()
	c, err := net.Dial("tcp", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, text); err != nil {
		t.Fatal(err)
	}
	method, _, _ := strings.Cut(text, " ")
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: method})
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return resp.StatusCode, resp.Header, string(body)
}

func TestStartsFast(t *testing.T) {
	begin := time.Now()
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	for _, a := range []net.Addr{r.app, r.files} {
		c, err := net.Dial("tcp", a.String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("listeners ready after %s, want 2 s at most", d)
	}
	for _, a := range []net.Addr{r.app, r.files} {
		ip, err := netip.ParseAddrPort(a.String())
		if err != nil || ip.Addr() != netip.MustParseAddr("127.0.0.2") {
			t.Errorf("listening on %s, want 127.0.0.2 only", a)
		}
	}
	if err := r.stop(); err != nil {
		t.Errorf("stop: %v", err)
	}
	if _, err := net.Dial("tcp", r.app.String()); err == nil {
		t.Error("the app listener is still open after stopping")
	}
}

// TestStopBeforeServe stops servers whose Serve has not run yet, as when Shelf
// is told to stop just after it starts. Both ports must be closed.
func TestStopBeforeServe(t *testing.T) {
	log := reqlog.New(io.Discard)
	var servers []*http.Server
	var listeners []net.Listener
	for _, name := range []string{"app", "files"} {
		ln, err := listen(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		servers = append(servers, newServer(log, name, nil, http.NotFoundHandler()))
		listeners = append(listeners, ln)
	}
	stop(t.Context(), log, servers, listeners)
	for i, ln := range listeners {
		if c, err := net.Dial("tcp", ln.Addr().String()); err == nil {
			_ = c.Close()
			t.Errorf("listener %d is still open after stopping", i)
		}
	}
}

// TestNotOnTailscaledForwardAddress dials 127.0.0.1, where tailscaled forwards
// tailnet ports that Serve does not handle (INV-10, threat S1).
func TestNotOnTailscaledForwardAddress(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	for name, a := range map[string]net.Addr{"app": r.app, "files": r.files} {
		_, port, err := net.SplitHostPort(a.String())
		if err != nil {
			t.Fatal(err)
		}
		c, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", port), 10*time.Second)
		if err == nil {
			_ = c.Close()
			t.Errorf("%s: 127.0.0.1:%s accepts connections", name, port)
		} else if !strings.Contains(err.Error(), "connection refused") {
			t.Errorf("%s: %v, want connection refused", name, err)
		}
	}
	_ = r.stop()
	if got := auditLines(t, r.log.String()); len(got) != 0 {
		t.Errorf("audit lines %q", got)
	}
}

// TestRefusesBadConfig checks each bad config of story 1.5 through run: an
// error, one ERROR line naming the key, and no listener.
func TestRefusesBadConfig(t *testing.T) {
	good := fmt.Sprintf(sample, t.TempDir())
	edit := func(old, repl string) string {
		if !strings.Contains(good, old) {
			t.Fatalf("sample lacks %q", old)
		}
		return strings.Replace(good, old, repl, 1)
	}
	for _, c := range []struct{ name, toml, key string }{
		{"unknown key", "read_onyl = true\n" + good, "read_onyl"},
		{"unknown nested key", edit("path =", "paht ="), "folder.paht"},
		{"no host", edit("host = \"shelf.example.ts.net\"\n", ""), "host"},
		{"no files port", edit("files_port = 8443\n", ""), "files_port"},
		{"undefined group", edit(`group  = "admins"`, `group = "nobody"`), "rules.group"},
		{"undefined folder", edit(`folder = "media"`, `folder = "nothing"`), "rules.folder"},
		{"bad access", edit(`"view"`, `"read"`), "rules.access"},
		{"no auth mode", edit("auth_mode = \"tailscale\"\n", ""), "auth_mode"},
		{"empty trusted proxies", edit(`["127.0.0.1"]`, "[]"), "trusted_proxies"},
		{"proxy not loopback", edit("127.0.0.1", "10.0.0.5"), "trusted_proxies"},
		{"proxy that Serve never uses", edit("127.0.0.1", "::1"), "trusted_proxies"},
		{"login that Serve never sends", edit("alice@example.com", "zoë@example.com"), "groups"},
		{"same listener ports", "app_listen_port = 8443\n" + good, "app_listen_port"},
		{"app port equals files port", "app_port = 8443\n" + good, "app_port"},
		{"bad app port", "app_port = 0\n" + good, "app_port"},
		{"missing folder directory", fmt.Sprintf(sample, t.TempDir()+"/missing"), "folder.path"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var log syncBuffer
			state := t.TempDir()
			at := paths{config: filepath.Join(t.TempDir(), "shelf.toml"), state: state}
			err := run(t.Context(), reqlog.New(&log), parsed(c.toml), at, unrestricted, func(net.Addr, net.Addr) {
				t.Error("listeners opened")
			})
			if dirExists(t, filepath.Join(state, "audit")) {
				t.Error("a refused start made the audit folder")
			}
			if !errors.Is(err, errRefused) {
				t.Errorf("run returned %v, want errRefused", err)
			}
			l := logLines(t, log.String())
			if len(l) != 1 || l[0]["level"] != "ERROR" || l[0]["key"] != c.key {
				t.Errorf("want one ERROR line for key %s, got %s", c.key, &log)
			}
			if strings.HasPrefix(c.name, "unknown") && (l[0]["line"] == nil || l[0]["column"] == nil) {
				t.Errorf("no line and column: %s", &log)
			}
		})
	}
}

// TestRefusesConfigDirAsFolder: config.Load compares paths as written, so only
// the opened directory shows that a folder is Shelf's own (INV-01).
func TestRefusesConfigDirAsFolder(t *testing.T) {
	config, state := t.TempDir(), t.TempDir()
	for name, dir := range map[string]string{"config": config, "state": state, "above": filepath.Dir(config)} {
		var log syncBuffer
		at := paths{config: filepath.Join(config, "shelf.toml"), state: state}
		err := run(t.Context(), reqlog.New(&log), parsed(fmt.Sprintf(sample, dir)), at, unrestricted, func(net.Addr, net.Addr) {
			t.Errorf("%s: listeners opened", name)
		})
		l := logLines(t, log.String())
		if !errors.Is(err, errRefused) || len(l) != 1 || l[0]["level"] != "ERROR" || l[0]["key"] != "folder.path" || strings.Contains(log.String(), dir) {
			t.Errorf("%s: %v, want one ERROR line for folder.path with no path in it: %s", name, err, &log)
		}
	}
}

// TestRestrictsBeforeListening: Landlock comes after the folders and the audit
// log are open and before the listeners (E01-REQ-27).
func TestRestrictsBeforeListening(t *testing.T) {
	state, media := t.TempDir(), t.TempDir()
	at := paths{config: filepath.Join(t.TempDir(), "shelf.toml"), state: state}
	port := 0
	load := func() (*config.Config, []config.Problem, error) {
		c, w, err := parsed(fmt.Sprintf(sample, media))()
		ln, lerr := net.Listen("tcp4", "127.0.0.2:0") // a port that was free just now
		if lerr != nil {
			t.Fatal(lerr)
		}
		port = ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		c.AppListenPort = port
		return c, w, err
	}
	var log syncBuffer
	calls := 0
	err := run(t.Context(), reqlog.New(&log), load, at, func(r *fsroot.Roots) error {
		calls++
		if _, err := r.List(t.Context(), "media", ".", 1); err != nil {
			t.Errorf("the folder is not open yet: %v", err)
		}
		if !dirExists(t, filepath.Join(state, "audit")) {
			t.Error("the audit log is not open yet")
		}
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.2:%d", port)); err == nil {
			_ = c.Close()
			t.Error("Shelf already listens")
		}
		return errors.New("half working")
	}, func(net.Addr, net.Addr) { t.Error("listeners opened after Landlock failed") })
	if !errors.Is(err, errRefused) || calls != 1 {
		t.Errorf("run returned %v after %d calls, want errRefused after 1", err, calls)
	}
}

func TestWritableFolders(t *testing.T) {
	const more = `
[[folder]]
name = "photos"
path = "/data/photos"

[[rules]]
group  = "family"
folder = "photos"
access = "view"
`
	for prefix, want := range map[string]string{"": "media=true photos=false ", "read_only = true\n": "media=false photos=false "} {
		c, _, err := parsed(prefix + fmt.Sprintf(sample, "/data/media") + more)()
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, f := range folders(c) {
			got += fmt.Sprintf("%s=%v ", f.Name, f.Writable)
		}
		if got != want {
			t.Errorf("%q: %s, want %s", prefix, got, want)
		}
	}
}

// TestWarnsOfNestedFolders: only nesting that widens somebody's access warns,
// and Shelf starts either way (I1).
func TestWarnsOfNestedFolders(t *testing.T) {
	const inner = `
[[folder]]
name = "private"
path = "%s"

[[rules]]
group  = "admins"
folder = "private"
access = "%s"
`
	const family = `
[[rules]]
group  = "family"
folder = "private"
access = "view"
`
	base := t.TempDir()
	apart := t.TempDir()
	const readOnly = "read_only = true\n"
	for name, c := range map[string]struct {
		top, toml string
		want      []string // the access each warning is about
	}{
		"family may not view it":        {"", fmt.Sprintf(inner, base, "modify"), []string{"view"}},
		"same access":                   {"", fmt.Sprintf(inner, base, "modify") + family, nil},
		"admins may not modify it":      {"", fmt.Sprintf(inner, base, "view") + family, []string{"modify"}},
		"both":                          {"", fmt.Sprintf(inner, base, "view"), []string{"view", "modify"}},
		"both in read-only":             {readOnly, fmt.Sprintf(inner, base, "view"), []string{"view"}},
		"nobody modifies in read-only":  {readOnly, fmt.Sprintf(inner, base, "view") + family, nil},
		"apart, though rules are alike": {"", fmt.Sprintf(inner, apart, "modify"), nil},
	} {
		r := start(t, parsed(c.top+fmt.Sprintf(sample, base)+c.toml))
		_ = r.stop()
		var got []string
		for _, l := range logLines(t, r.log.String()) {
			if l["level"] == "WARN" {
				got = append(got, fmt.Sprint(l["key"], ": ", l["problem"]))
			}
		}
		ok := len(got) == len(c.want)
		for i := 0; ok && i < len(got); i++ {
			ok = strings.HasPrefix(got[i], "folder.path: folder 2 is inside folder 1") && strings.Contains(got[i], "may "+c.want[i]+" folder 1")
		}
		if !ok {
			t.Errorf("%s: %q, want a warning about each of %q", name, got, c.want)
		}
		if strings.Contains(r.log.String(), base) || strings.Contains(r.log.String(), "private") {
			t.Errorf("%s: the log holds a config value: %s", name, r.log)
		}
	}
}

func TestOwnConfigWarnsThenStarts(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir()), config.Problem{Message: "owned by Shelf"}))
	_ = r.stop()
	warns := 0
	for _, l := range logLines(t, r.log.String()) {
		if l["level"] == "WARN" {
			warns++
		}
	}
	if warns != 1 {
		t.Errorf("%d WARN lines, want 1: %s", warns, r.log)
	}
}

func TestStateDir(t *testing.T) {
	for path, want := range map[string]string{
		"/config/shelf.toml": "/config/state",
		"/x/a.toml":          "/x/state",
	} {
		if got := stateDir(path); got != want {
			t.Errorf("-config %s: state directory %s, want %s", path, got, want)
		}
	}
}

// wantAuditStep checks that the log's only ERROR line is about the audit file
// and names step, or that there is none if step is empty.
func wantAuditStep(t *testing.T, log, step string) {
	t.Helper()
	var got []string
	for _, l := range logLines(t, log) {
		if l["level"] == "ERROR" {
			got = append(got, fmt.Sprint(l["step"]))
		}
	}
	if strings.Join(got, ",") != step {
		t.Errorf("ERROR lines for steps %q, want %q:\n%s", got, step, log)
	}
}

func TestStartOpensAuditFolder(t *testing.T) {
	state := t.TempDir()
	r := startIn(t, parsed(fmt.Sprintf(sample, t.TempDir())), state)
	if !dirExists(t, filepath.Join(state, "audit")) {
		t.Error("no audit folder")
	}
	_ = r.stop()
	wantAuditStep(t, r.log.String(), "")
}

func TestStartsWithoutStateDir(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	r := startIn(t, parsed(fmt.Sprintf(sample, t.TempDir())), state)
	if code, _, _ := raw(t, r.app, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n"); code != 200 {
		t.Errorf("healthz: %d", code)
	}
	_ = r.stop()
	wantAuditStep(t, r.log.String(), "dir")
	if dirExists(t, state) {
		t.Error("Shelf made the state directory")
	}
}

// TestSecondShelfOnOneStateDir also checks that the lock ends with the Shelf
// that holds it.
func TestSecondShelfOnOneStateDir(t *testing.T) {
	state, load := t.TempDir(), parsed(fmt.Sprintf(sample, t.TempDir()))
	first := startIn(t, load, state)
	second := startIn(t, load, state)
	_ = second.stop()
	wantAuditStep(t, second.log.String(), "lock")
	_ = first.stop()
	wantAuditStep(t, first.log.String(), "")

	third := startIn(t, load, state)
	_ = third.stop()
	wantAuditStep(t, third.log.String(), "")
}

func TestPortTaken(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.2:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	load := func() (*config.Config, []config.Problem, error) {
		c, w, err := parsed(fmt.Sprintf(sample, t.TempDir()))()
		c.FilesListenPort = ln.Addr().(*net.TCPAddr).Port
		return c, w, err
	}
	var log syncBuffer
	if err := run(t.Context(), reqlog.New(&log), load, paths{config: filepath.Join(t.TempDir(), "shelf.toml"), state: t.TempDir()}, unrestricted, nil); !errors.Is(err, errRefused) {
		t.Errorf("run returned %v, want errRefused: %s", err, &log)
	}
}

func TestHealthz(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	code, h, body := raw(t, r.app, "GET /healthz HTTP/1.1\r\nHost: x\r\nTailscale-User-Login: alice@example.com\r\n\r\n")
	if code != 200 || body != "ok\n" {
		t.Errorf("healthz: %d %q", code, body)
	}
	if len(h.Values("Set-Cookie")) != 0 || !strings.Contains(h.Get("Content-Security-Policy"), "https://shelf.example.ts.net:8443") {
		t.Errorf("healthz headers: %v", h)
	}
}

// signInRequest is a GET / with headers as Tailscale Serve sends them.
func signInRequest(login, cookie string) string {
	s := "GET / HTTP/1.1\r\nHost: shelf.example.ts.net\r\nX-Forwarded-For: 100.64.0.1\r\nTailscale-User-Login: " + login + "\r\n"
	if cookie != "" {
		s += "Cookie: " + cookie + "\r\n"
	}
	return s + "\r\n"
}

// newCookie returns the name=value of the cookie a response sets, or "".
func newCookie(h http.Header) string {
	c, _, _ := strings.Cut(h.Get("Set-Cookie"), ";")
	return c
}

// auditLines returns "sub result source_ip" for each audit line on stdout.
func auditLines(t *testing.T, log string) []string {
	t.Helper()
	var out []string
	for _, l := range logLines(t, log) {
		if l["msg"] == "audit" {
			out = append(out, fmt.Sprint(l["sub"], " ", l["result"], " ", l["source_ip"]))
		}
	}
	return out
}

// TestSignInAcrossRestart signs in through the real listener, then restarts
// Shelf: the old cookie gives a new session without a prompt.
func TestSignInAcrossRestart(t *testing.T) {
	const alice = "alice@example.com"
	state, load := t.TempDir(), parsed(fmt.Sprintf(sample, t.TempDir()))
	cookie := ""
	for _, when := range []string{"first start", "restart"} {
		r := startIn(t, load, state)
		code, h, body := raw(t, r.app, signInRequest(alice, cookie))
		next := newCookie(h)
		if code != 200 || next == "" || next == cookie || !strings.Contains(body, `<a href="/browse/media">media</a>`) {
			t.Fatalf("%s: %d, new cookie %v: %s", when, code, next != "" && next != cookie, body)
		}
		cookie = next
		if code, h, _ := raw(t, r.app, signInRequest(alice, cookie)); code != 200 || newCookie(h) != "" {
			t.Errorf("%s: the session did not go on: %d", when, code)
		}
		_ = r.stop()
		if got := auditLines(t, r.log.String()); len(got) != 1 || got[0] != alice+" ok 100.64.0.1" {
			t.Errorf("%s: audit lines %q", when, got)
		}
		if _, id, _ := strings.Cut(cookie, "="); id == "" || strings.Contains(r.log.String(), id) {
			t.Errorf("%s: the session ID is in the log", when)
		}
		wantAuditStep(t, r.log.String(), "")
	}
}

// TestUntrustedPeer sends a forged identity from another loopback address,
// which is not in trusted_proxies (INV-10, threat S1).
func TestUntrustedPeer(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 3)}, Timeout: 10 * time.Second}
	c, err := d.Dial("tcp4", r.app.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := io.WriteString(c, signInRequest("alice@example.com", "")); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 403 || newCookie(resp.Header) != "" {
		t.Errorf("forged identity: %d %v", resp.StatusCode, resp.Header)
	}
	_ = c.Close()
	_ = r.stop()
	if got := auditLines(t, r.log.String()); len(got) != 1 || got[0] != " refused 127.0.0.3" {
		t.Errorf("audit lines %q", got)
	}
}

// TestFilesPortWithoutLink: a cookie or a login opens nothing there.
func TestFilesPortWithoutLink(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	for _, headers := range []string{
		"Host: x\r\n",
		"Host: shelf.example.ts.net\r\n",
		"Host: shelf.example.ts.net\r\nCookie: __Host-session=abc\r\nTailscale-User-Login: alice@example.com\r\n",
	} {
		for _, method := range []string{"GET", "HEAD", "POST", "OPTIONS", "PUT", "DELETE", "BREW"} {
			for _, path := range []string{"/", "/healthz", "/static/htmx.min.js", "/f/x", "//x", "/a/../b", "/a/%2e%2e/b", "/x/", "*", "http://x/healthz"} {
				code, h, body := raw(t, r.files, method+" "+path+" HTTP/1.1\r\n"+headers+"Content-Length: 0\r\n\r\n")
				want := "404 page not found\n"
				if method == "HEAD" {
					want = ""
				}
				if code != 404 || body != want || h.Get("Location") != "" || len(h.Values("Set-Cookie")) != 0 || h.Get("Content-Security-Policy") != "sandbox; default-src 'none'" {
					t.Errorf("%s %s: %d %q %v", method, path, code, body, h)
				}
			}
		}
	}
}

// TestLinksStayOutOfLogs opens a photo through both real listeners, then uses
// its link in every way that fails. No part of a link is in a log line, and
// after a restart the link is dead (E02-REQ-10, E02-REQ-16, threat I4).
func TestLinksStayOutOfLogs(t *testing.T) {
	dir, err := filepath.Abs("testdata/view")
	if err != nil {
		t.Fatal(err)
	}
	load := parsed(fmt.Sprintf(sample, dir))
	r := start(t, load)
	code, _, body := raw(t, r.app, strings.Replace(signInRequest("alice@example.com", ""), "GET / ", "GET /view/media/photo.jpg ", 1))
	_, link, _ := strings.Cut(body, `src="https://shelf.example.ts.net:8443/f/`)
	link, _, _ = strings.Cut(link, `"`)
	if code != 200 || len(link) < 100 {
		t.Fatalf("no link on the page: %d %s", code, body)
	}
	request := func(r *running, line string) (int, http.Header, string) {
		return raw(t, r.files, line+" HTTP/1.1\r\nHost: x\r\nReferer: https://x/f/"+link+"\r\n\r\n")
	}
	if code, h, body := request(r, "GET /f/"+link); code != 200 || h.Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(body, "\xff\xd8\xff") {
		t.Errorf("the photo: %d %v", code, h)
	}
	if code, _, _ := request(r, "HEAD /f/"+link); code != 200 {
		t.Errorf("HEAD: %d", code)
	}
	for _, line := range []string{
		"POST /f/" + link, "DELETE /f/" + link, "GET /f/" + link + "A", "GET /f/" + link[1:], "GET /f/" + link + "/x", "GET /f/" + link + "/",
		"GET //f/" + link, "GET /" + link, "GET /?" + link, "GET /f/x?" + link, "GET /f/%41" + link, link + " /",
	} {
		if code, _, body := request(r, line); code != 404 || body != "404 page not found\n" {
			t.Errorf("%.12s: %d %q", line, code, body)
		}
	}
	// net/http refuses these itself.
	for _, text := range []string{
		"GET /f/" + link + " HTTP/1.1\r\n" + link + "\r\n\r\n", "GET /f/%zz" + link + " HTTP/1.1\r\nHost: x\r\n\r\n",
		"GET /f/" + link + " HTTP/" + link + "\r\n\r\n", "GET /f/" + link + strings.Repeat("A", 40<<10) + " HTTP/1.1\r\nHost: x\r\n\r\n",
	} {
		if code, _, _ := raw(t, r.files, text); code < 400 {
			t.Errorf("a malformed request: %d", code)
		}
	}
	_ = r.stop() // every line is written by now
	if !strings.Contains(r.log.String(), `"route":"GET /f/{link}"`) {
		t.Errorf("the log lacks the files route, so this checks nothing: %s", r.log)
	}
	for i := range len(link) - 11 {
		if strings.Contains(r.log.String(), link[i:i+12]) {
			t.Fatalf("a part of the link is in the log:\n%s", r.log)
		}
	}
	if strings.Contains(r.log.String(), "photo") {
		t.Errorf("the path is in the log:\n%s", r.log)
	}

	next := start(t, load)
	if code, _, body := request(next, "GET /f/"+link); code != 404 || body != "404 page not found\n" {
		t.Errorf("after a restart: %d %q", code, body)
	}
}

// TestServerLimits writes the limits out, so that loosening one takes a change
// here too (threat D2).
func TestServerLimits(t *testing.T) {
	files, err := newFilesServer(content.Options{Log: reqlog.New(io.Discard)})
	if err != nil {
		t.Fatal(err)
	}
	for listener, s := range map[string]*http.Server{
		"app":   newServer(reqlog.New(io.Discard), "app", nil, http.NotFoundHandler()),
		"files": files,
	} {
		for name, c := range map[string]struct{ got, want time.Duration }{
			"read header": {s.ReadHeaderTimeout, 5 * time.Second},
			"read":        {s.ReadTimeout, 30 * time.Second},
			"write":       {s.WriteTimeout, 60 * time.Second},
			"idle":        {s.IdleTimeout, 120 * time.Second},
		} {
			if c.got != c.want {
				t.Errorf("%s: %s timeout %s, want %s", listener, name, c.got, c.want)
			}
		}
		if s.MaxHeaderBytes != 32*1024 {
			t.Errorf("%s: header limit %d bytes, want 32 KiB", listener, s.MaxHeaderBytes)
		}
	}
}

// zeros is a folder whose every file is this many zero bytes. Lint bans package
// os's calls in this package, so a test cannot write a large file.
type zeros int64

func (z zeros) Open(string, string) (*fsroot.Contents, error) {
	return &fsroot.Contents{ReadSeekCloser: unclosed{io.NewSectionReader(zeroAt{}, 0, int64(z))}, Size: int64(z)}, nil
}

type zeroAt struct{}

func (zeroAt) ReadAt(b []byte, _ int64) (int, error) { clear(b); return len(b), nil }

type unclosed struct{ io.ReadSeeker }

func (unclosed) Close() error { return nil }

// TestSlowClient: a client that takes a file slowly but steadily gets all of it
// from the real files server, though that takes many times the write limit
// (E02-REQ-26, threat D2). Without the small send buffer, one write would wait
// for longer than the limit, and the server would cut the client off.
func TestSlowClient(t *testing.T) {
	const (
		size  = 6 << 20
		limit = 600 * time.Millisecond
		rate  = 1 << 20 // bytes a second
	)
	sessions := session.NewStore(time.Now)
	links := viewlink.New(sessions)
	s, err := newFilesServer(content.Options{Links: links, Files: zeros(size), Log: reqlog.New(io.Discard), WriteLimit: limit})
	if err != nil {
		t.Fatal(err)
	}
	// The response runs well past both of these too.
	s.ReadTimeout, s.WriteTimeout = limit, limit
	ln, err := listen(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Serve(ln) }()
	defer func() { _ = s.Close() }()
	link, err := links.Mint(sessions.Create("alice"), "media", "a.mp3")
	if err != nil {
		t.Fatal(err)
	}

	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(time.Minute))
	if _, err := io.WriteString(c, "GET /f/"+link+" HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReaderSize(c, 16), nil)
	if err != nil {
		t.Fatal(err)
	}
	begin, got := time.Now(), int64(0)
	for tick := 10 * time.Millisecond; got < size; time.Sleep(tick) {
		// What is due by now, so that a late tick changes nothing.
		due := min(int64(time.Since(begin).Seconds()*rate)+1, size)
		n, err := io.CopyN(io.Discard, resp.Body, due-got)
		if got += n; err != nil {
			t.Fatalf("cut off after %d of %d bytes and %s: %v", got, int64(size), time.Since(begin), err)
		}
	}
	if d := time.Since(begin); d < 5*limit {
		t.Errorf("all of it arrived in %s, so this checks nothing", d)
	}
}

// TestLargeHeaders wants both listeners to refuse headers over the limit.
func TestLargeHeaders(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	for name, c := range map[string]struct {
		addr net.Addr
		fits int // the status when the headers are within the limit
	}{"app": {r.app, 200}, "files": {r.files, 404}} {
		// net/http allows 4 KiB more than the limit.
		for size, want := range map[int]int{30 << 10: c.fits, 40 << 10: http.StatusRequestHeaderFieldsTooLarge} {
			code, _, _ := raw(t, c.addr, "GET /healthz HTTP/1.1\r\nHost: x\r\nX-Large: "+strings.Repeat("a", size)+"\r\n\r\n")
			if code != want {
				t.Errorf("%s, %d header bytes: %d, want %d", name, size, code, want)
			}
		}
	}
}

// TestServerErrorLog: net/http's own messages go to Shelf's log as JSON, and a
// panic report is cut, because it holds the panic's value (INV-14).
func TestServerErrorLog(t *testing.T) {
	const secret = "s3cr3t-m4rker"
	var log syncBuffer
	for _, name := range []string{"app", "files"} {
		s := newServer(reqlog.New(&log), name, nil, http.NotFoundHandler())
		if s.ErrorLog == nil {
			t.Fatalf("%s: net/http would log to stderr itself", name)
		}
		s.ErrorLog.Print("http: Accept error: " + name)
		s.ErrorLog.Printf("http: panic serving 127.0.0.1:1: %s", secret)
	}
	var got []string
	for _, l := range logLines(t, log.String()) {
		got = append(got, fmt.Sprint(l["level"], " ", l["listener"], " ", l["error"]))
	}
	want := []string{
		"WARN app http: Accept error: app", "WARN app http: panic outside a request handler",
		"WARN files http: Accept error: files", "WARN files http: panic outside a request handler",
	}
	if !slices.Equal(got, want) || strings.Contains(log.String(), secret) {
		t.Errorf("log lines %q, want %q", got, want)
	}
}

// TestErrorPage: run gives the app listener its error page. The page holds the
// request ID that is in the log.
func TestErrorPage(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	code, h, body := raw(t, r.app, "GET /none HTTP/1.1\r\nHost: x\r\n\r\n")
	_ = r.stop() // the request line is written by now
	var ids []string
	for _, l := range logLines(t, r.log.String()) {
		if l["msg"] == "request" && l["listener"] == "app" {
			ids = append(ids, fmt.Sprint(l["request_id"]))
		}
	}
	if len(ids) != 1 {
		t.Fatalf("%d request lines, want 1: %s", len(ids), r.log)
	}
	if !strings.Contains(r.log.String(), fmt.Sprintf(`"status":404,"bytes":%d,`, len(body))) {
		t.Errorf("the log lacks the page's %d bytes: %s", len(body), r.log)
	}
	if code != 404 || h.Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(body, "<html") || !strings.Contains(body, ids[0]) {
		t.Errorf("want the 404 page with request ID %s: %d %v %s", ids[0], code, h, body)
	}
}

// TestSlowHeaders sends a header byte each second and wants the connection
// closed at the read-header timeout on both listeners.
func TestSlowHeaders(t *testing.T) {
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	var wg sync.WaitGroup
	for name, addr := range map[string]net.Addr{"app": r.app, "files": r.files} {
		wg.Go(func() {
			c, err := net.Dial("tcp", addr.String())
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = c.Close() }()
			begin := time.Now()
			closed := make(chan error, 1)
			go func() {
				_ = c.SetReadDeadline(begin.Add(3 * readHeaderTimeout))
				_, err := io.Copy(io.Discard, c)
				closed <- err
			}()
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			text := "GET /healthz HTTP/1.1\r\nHost: shelf.example.ts.net\r\n"
			for i := 0; ; i++ {
				select {
				case err := <-closed:
					var ne net.Error
					if errors.As(err, &ne) && ne.Timeout() {
						t.Errorf("%s: still open after %s", name, time.Since(begin))
					}
					if d := time.Since(begin); d < readHeaderTimeout-time.Second || d > readHeaderTimeout+3*time.Second {
						t.Errorf("%s: closed after %s, want about %s", name, d, readHeaderTimeout)
					}
					return
				case <-tick.C:
					_, _ = c.Write([]byte{text[i%len(text)]}) // fails once the server closes
				}
			}
		})
	}
	wg.Wait()
}

// TestLogsHoldNoSecrets sends secrets everywhere a request can carry them, to
// both listeners, and wants none in the log (INV-14, I4).
func TestLogsHoldNoSecrets(t *testing.T) {
	const secret = "s3cr3t-m4rker"
	r := start(t, parsed(fmt.Sprintf(sample, t.TempDir())))
	headers := "Host: " + secret + "\r\nCookie: __Host-session=" + secret + "\r\nX-CSRF-Token: " + secret +
		"\r\nTailscale-User-Login: " + secret + "\r\nX-Request-Id: " + secret + "\r\nReferer: https://x/" + secret + "\r\n"
	n := 0
	for _, addr := range []net.Addr{r.app, r.files} {
		for _, line := range []string{"GET /healthz?t=" + secret, "GET /static/" + secret, "GET /f/" + secret, "POST /" + secret, "GET //" + secret, secret + " /healthz"} {
			raw(t, addr, line+" HTTP/1.1\r\n"+headers+"Content-Length: "+fmt.Sprint(len(secret))+"\r\n\r\n"+secret)
			n++
		}
		// A malformed request, which net/http refuses itself.
		raw(t, addr, "GET /"+secret+" HTTP/1.1\r\n"+secret+"\r\n\r\n")
	}
	_ = r.stop() // every request line is written by now
	if strings.Contains(r.log.String(), secret) {
		t.Errorf("the log holds a secret:\n%s", r.log)
	}
	requests := 0
	for _, l := range logLines(t, r.log.String()) {
		if l["msg"] == "request" {
			requests++
			if l["request_id"] == "" || l["route"] == nil || l["status"] == nil || l["duration_ms"] == nil || l["bytes"] == nil {
				t.Errorf("incomplete request line: %v", l)
			}
		}
	}
	if requests != n {
		t.Errorf("%d request lines for %d requests", requests, n)
	}
}
