package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/identity"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/viewlink"
)

const body404 = "404 page not found\n"

// env is the files listener's handler as Shelf runs it, on a fake clock.
type env struct {
	h     http.Handler
	links *viewlink.Links
	store *session.Store
	s     session.Session
	clock time.Time
	log   bytes.Buffer

	files map[string]string // by folder and path
	err   error             // what Open answers, if set
	open  func() *fsroot.Contents
	calls []string

	thumbs *cache

	mu             sync.Mutex // for Open and Close
	opened, closed int
}

func (e *env) Open(folder, path string) (*fsroot.Contents, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, folder+"/"+path)
	text, ok := e.files[folder+"/"+path]
	switch {
	case e.err != nil:
		return nil, e.err
	case e.open != nil:
		return e.open(), nil
	case !ok:
		return nil, fsroot.ErrNotFound
	}
	return e.contents(strings.NewReader(text), len(text)), nil
}

// contents is an open file, which counts as one until it is closed.
func (e *env) contents(r io.Reader, size int) *fsroot.Contents {
	e.opened++
	return &fsroot.Contents{ReadSeekCloser: counted{r, e}, Size: int64(size)}
}

type counted struct {
	io.Reader
	e *env
}

// Seek reads up to the offset, from the start of the file.
func (c counted) Seek(offset int64, whence int) (int64, error) {
	if whence != io.SeekStart {
		return 0, errors.New("seek: not from the start")
	}
	n, err := io.CopyN(io.Discard, c.Reader, offset)
	if errors.Is(err, io.EOF) {
		err = nil // a file can be sought past its end
	}
	return n, err
}

func (c counted) Close() error {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	c.e.closed++
	return nil
}

// wantClosed checks that files were opened since the last call, and all closed.
func (e *env) wantClosed(t *testing.T, what string) {
	t.Helper()
	if e.opened == 0 || e.closed != e.opened {
		t.Errorf("%s: %d files opened, %d closed", what, e.opened, e.closed)
	}
	e.opened, e.closed = 0, 0
}

// wantNoLink checks that no part of the link is in the log (E02-REQ-16).
func (e *env) wantNoLink(t *testing.T, what, link string) {
	t.Helper()
	if !strings.Contains(e.log.String(), `"msg":"request"`) || len(link) < 12 {
		t.Fatalf("%s: no request in the log, or no link, so this checks nothing", what)
	}
	for i := range len(link) - 11 {
		if strings.Contains(e.log.String(), link[i:i+12]) {
			t.Errorf("%s: a part of the link is in the log: %s", what, &e.log)
			return
		}
	}
}

func newEnv(t *testing.T, routes ...authz.Route) *env {
	t.Helper()
	return newEnvWith(t, nil, routes...)
}

// newEnvWith is newEnv with options that set changes.
func newEnvWith(t *testing.T, set func(*Options), routes ...authz.Route) *env {
	t.Helper()
	e := &env{clock: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC), files: map[string]string{"media/a.jpg": "a photo"}, thumbs: newCache()}
	e.store = session.NewStore(func() time.Time { return e.clock })
	e.links = viewlink.New(e.store)
	e.s = e.store.Create("alice")
	log := reqlog.New(&e.log)
	o := Options{Trusted: []netip.Addr{netip.MustParseAddr("127.0.0.1")}, Links: e.links, Files: e, Thumbs: e.thumbs, Log: log, WriteLimit: time.Minute}
	if set != nil {
		set(&o)
	}
	g := Routes(o)
	for _, r := range routes {
		g.Add(r)
	}
	h, err := handler(o, g)
	if err != nil {
		t.Fatal(err)
	}
	e.h = reqlog.Middleware(log, "files", ErrorPage, h)
	return e
}

func (e *env) link(t *testing.T, folder, path string) string {
	t.Helper()
	link, err := e.links.Mint(e.s, folder, path)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func (e *env) do(method, target string, header http.Header) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.RemoteAddr = "127.0.0.1:1000"
	maps.Copy(r.Header, header)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func (e *env) get(link string) *httptest.ResponseRecorder { return e.do("GET", "/f/"+link, nil) }

// wantHeaders checks that the response has exactly the review's headers and the
// ones given; length is empty if there is none (E02-REQ-19). more are the names
// and values of others.
func wantHeaders(t *testing.T, what string, rec *httptest.ResponseRecorder, contentType, disposition, length string, more ...string) {
	t.Helper()
	want := http.Header{
		"Content-Security-Policy":      {"sandbox; default-src 'none'"},
		"X-Content-Type-Options":       {"nosniff"},
		"Referrer-Policy":              {"no-referrer"},
		"Cache-Control":                {"no-store"},
		"Cross-Origin-Resource-Policy": {"same-site"},
		"Content-Type":                 {contentType},
		"Content-Disposition":          {disposition},
	}
	if length != "" {
		want.Set("Content-Length", length)
	}
	for len(more) > 1 {
		want.Set(more[0], more[1])
		more = more[2:]
	}
	if got := rec.Header(); !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%s: headers\n%q, want\n%q", what, got, want)
	}
}

func want404(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != 404 || rec.Body.String() != body404 {
		t.Errorf("%s: %d %q, want the 404", what, rec.Code, rec.Body)
	}
	wantHeaders(t, what, rec, "text/plain; charset=utf-8", "inline", "")
}

func TestRouteAudit(t *testing.T) {
	g := Routes(Options{})
	for _, err := range g.Audit() {
		t.Error(err)
	}
	if len(g.Routes()) == 0 {
		t.Error("the files registry is empty, so the audit checks nothing")
	}
}

// routeSamples is a request for every registered route, with LINK for a link to
// media/a.jpg, and what a GET gives.
var routeSamples = map[string]struct {
	path, body string
	more       []string // headers of its own
}{
	"GET /f/{link}":       {"/f/LINK", "a photo", []string{"Accept-Ranges", "bytes"}},
	"GET /f/{link}/thumb": {"/f/LINK/thumb", "smaller", nil},
}

// TestEveryRoute: each route answers with all headers, needs a link, and
// answers every failure alike (INV-03, INV-05).
func TestEveryRoute(t *testing.T) {
	for _, r := range Routes(Options{}).Routes() {
		key := r.Method + " " + r.Pattern
		sample, ok := routeSamples[key]
		if !ok {
			t.Errorf("route %s has no sample request", key)
			continue
		}
		e := newEnvWith(t, func(o *Options) {
			o.thumbnail = func(context.Context, io.Reader, int64) ([]byte, error) { return []byte("smaller"), nil }
		})
		at := func(link string) string { return strings.ReplaceAll(sample.path, "LINK", link) }
		good := e.link(t, "media", "a.jpg")

		for _, method := range []string{"GET", "HEAD"} {
			rec := e.do(method, at(good), nil)
			want := map[string]string{"GET": sample.body}[method]
			if rec.Code != 200 || rec.Body.String() != want {
				t.Errorf("%s %s: %d %q", method, key, rec.Code, rec.Body)
			}
			wantHeaders(t, method+" "+key, rec, "image/jpeg", "inline", "7", sample.more...)
			if got := e.lastBytes(t); got != len(want) {
				t.Errorf("%s %s: %d bytes in the log, want %d", method, key, got, len(want))
			}
			e.wantClosed(t, method+" "+key)
		}
		for _, method := range []string{"POST", "PUT", "DELETE", "PATCH", "OPTIONS", "BREW"} {
			want404(t, method+" "+key, e.do(method, at(good), nil))
		}
		want404(t, key+" with a changed link", e.do("GET", at(good[:len(good)-2]), nil))

		e.err = errors.New("openat: permission denied")
		want404(t, key+" with an unreadable file", e.do("GET", at(good), nil))
		e.err = nil
		delete(e.files, "media/a.jpg")
		want404(t, key+" with a missing file", e.do("GET", at(good), nil))
		e.open = func() *fsroot.Contents { panic("s3cr3t-m4rker " + good) }
		wantPanic(t, e, key, e.do("GET", at(good), nil))
		e.wantNoLink(t, key, good)
	}
}

func wantPanic(t *testing.T, e *env, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != 500 || !strings.HasPrefix(rec.Body.String(), "Internal Server Error\nRequest ID: ") || strings.Contains(rec.Body.String()+e.log.String(), "s3cr3t") {
		t.Errorf("%s: a panic gives %d %q", what, rec.Code, rec.Body)
	}
	wantHeaders(t, what+" that panics", rec, "text/plain; charset=utf-8", "inline", "")
}

// TestLatePanic: what a handler set for its file does not stay on the 500.
func TestLatePanic(t *testing.T) {
	e := newEnv(t, authz.Route{Method: "GET", Pattern: "/late/{link}", Access: authz.ViewingLink,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("Content-Length", "1000")
			w.Header().Del("Content-Security-Policy")
			panic("s3cr3t-m4rker")
		})})
	// The authorizer takes the link from the start of the path.
	want404(t, "a link at another route's address", e.do("GET", "/late/"+e.link(t, "media", "a.jpg"), nil))

	e = newEnv(t, authz.Route{Method: "GET", Pattern: "/f/{link}/late", Access: authz.ViewingLink,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("Content-Length", "1000")
			w.Header().Del("Content-Security-Policy")
			panic("s3cr3t-m4rker")
		})})
	wantPanic(t, e, "/f/{link}/late", e.do("GET", "/f/"+e.link(t, "media", "a.jpg")+"/late", nil))
}

func TestNoRouteIs404(t *testing.T) {
	e := newEnv(t)
	good := e.link(t, "media", "a.jpg")
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "OPTIONS", "DELETE", "PATCH"} {
		for _, path := range []string{"/", "/healthz", "/static/htmx.min.js", "/f", "/f/", "/f/x", "//x", "/a/../b", "/x/", "//f/" + good, "/f/" + good + "/", "/f/" + good + "/x", "/f/x/../" + good} {
			rec := e.do(method, path, nil)
			if rec.Header().Get("Location") != "" {
				t.Errorf("%s %s: a redirect", method, path)
			}
			want404(t, method+" "+path, rec)
		}
	}
	if len(e.calls) != 0 {
		t.Errorf("fsroot was asked for %q", e.calls)
	}
}

// TestBadLink: every refusal is the same 404 and opens nothing (E02-REQ-11 to
// E02-REQ-14, E02-REQ-20). Package viewlink tests more of them.
func TestBadLink(t *testing.T) {
	e := newEnv(t)
	e.files["media/b.jpg"] = "another photo"
	good := e.link(t, "media", "a.jpg")
	foreign := newEnv(t)
	foreign.s.Link = e.s.Link
	for name, link := range map[string]string{
		"cut":                       good[:len(good)-1],
		"added":                     good + "A",
		"changed":                   "B" + good[1:],
		"foreign key":               foreign.link(t, "media", "a.jpg"),
		"line break":                good + "%0A",
		"line break inside":         good[:9] + "%0D%0A" + good[9:],
		"percent-encoded character": fmt.Sprintf("%%%02X%s", good[0], good[1:]),
		"percent-encoded last":      fmt.Sprintf("%s%%%02x", good[:len(good)-1], good[len(good)-1]),
		"8 KB and more":             strings.Repeat("A", 8193),
		"the session ID":            e.s.ID,
		"the link ID":               e.s.Link,
		"the path":                  "a.jpg",
	} {
		want404(t, name, e.get(link))
	}
	if len(e.calls) != 0 {
		t.Errorf("fsroot was asked for %q", e.calls)
	}
	if rec := e.get(good); rec.Code != 200 {
		t.Errorf("the good link gives %d, so this checks nothing", rec.Code)
	}
}

// TestSignedBadPath: a right signature does not make a path right. fsroot is
// never asked for one (INV-04, threat T1).
func TestSignedBadPath(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{
		"", "/", "/etc/passwd", "a/", "a//b", "./a", "a/./b", "..", "../private/a", "a/../b", "a/..", "a/../../etc/passwd",
		"a\x00", "a\x00.jpg", `\`, `..\etc`, `a\b`, "\xff", "a/\xff", "\xc0\xae\xc0\xae/etc",
	} {
		want404(t, fmt.Sprintf("%q", p), e.get(e.link(t, "media", p)))
	}
	if len(e.calls) != 0 {
		t.Errorf("fsroot was asked for %q", e.calls)
	}
}

// TestLinkIsTheOnlyProof (E02-REQ-22, threat S1).
func TestLinkIsTheOnlyProof(t *testing.T) {
	e := newEnv(t)
	signedIn := http.Header{"Tailscale-User-Login": {"alice"}, "Cookie": {e.s.Cookie().String()}}
	for _, path := range []string{"/", "/f/", "/f/x", "/f/a.jpg", "/f/media/a.jpg", "/media/a.jpg", "/f/" + e.s.ID} {
		want404(t, path, e.do("GET", path, signedIn))
	}
	good := "/f/" + e.link(t, "media", "a.jpg")
	for name, h := range map[string]http.Header{"none": nil, "another login": {"Tailscale-User-Login": {"mallory"}}, "another cookie": {"Cookie": {"__Host-session=x"}}} {
		rec := e.do("GET", good, h)
		if rec.Code != 200 || rec.Body.String() != "a photo" || len(rec.Header().Values("Set-Cookie")) != 0 {
			t.Errorf("%s: %d %q", name, rec.Code, rec.Body)
		}
	}
	if !e.store.Activity(e.s.Link) {
		t.Error("another login's request ended the session")
	}
}

// TestSessionLimits: a files request is activity, and a link ends with its
// session (E02-REQ-13, E02-REQ-15).
func TestSessionLimits(t *testing.T) {
	e := newEnv(t)
	good := e.link(t, "media", "a.jpg")
	for range 122 { // past 61 minutes
		e.clock = e.clock.Add(30 * time.Second)
		if rec := e.get(good); rec.Code != 200 {
			t.Fatalf("%d at %s", rec.Code, e.clock)
		}
	}
	if _, ok := e.store.Resume(e.s.ID, "alice"); !ok {
		t.Fatal("the session ended while its files were in use")
	}
	e.clock = e.clock.Add(time.Hour)
	want404(t, "after an hour with no request", e.get(good))
	e.wantNoLink(t, "an ended session", good)
}

func TestTypesAndNames(t *testing.T) {
	const octets = "application/octet-stream"
	for name, want := range map[string]struct{ contentType, disposition string }{
		"a.jpg":         {"image/jpeg", "inline"},
		"A.JPEG":        {"image/jpeg", "inline"},
		"clip.MP4":      {"video/mp4", "inline"},
		"song.opus":     {"audio/ogg", "inline"},
		"draw.svg":      {"image/svg+xml", "attachment"},
		"page.html":     {octets, "attachment"},
		"notes.txt":     {octets, "attachment"},
		"a.pdf":         {octets, "attachment"},
		"README":        {octets, "attachment"},
		`q"uo'te;.html`: {octets, "attachment"},
		"new\r\nSet-Cookie: x=y\r\n\r\n<script>.html": {octets, "attachment"},
		"tab\t; filename=evil.exe":                    {octets, "attachment"},
		"photo\u202egpj.exe":                          {octets, "attachment"},
		"ünï %41 100%.zip":                            {octets, "attachment"},
		`"; filename="a.jpg`:                          {"image/jpeg", "inline"},
	} {
		e := newEnv(t)
		// The contents never matter: this is a page saved under every name.
		e.files["media/sub/"+name] = "<!DOCTYPE html><script>alert(1)</script>"
		rec := e.get(e.link(t, "media", "sub/"+name))
		got := rec.Header().Get("Content-Disposition")
		wantHeaders(t, name, rec, want.contentType, got, "40", "Accept-Ranges", "bytes")
		kind, params, err := mime.ParseMediaType(got)
		if err != nil || rec.Code != 200 || kind != want.disposition {
			t.Errorf("%q: %d, disposition %q, %v", name, rec.Code, got, err)
		}
		if kind == "inline" && got != "inline" || kind == "attachment" && (len(params) != 1 || params["filename"] != name) {
			t.Errorf("%q: disposition %q", name, got)
		}
		for _, c := range []byte(got) {
			if c < ' ' && c != '\t' || c > '~' {
				t.Errorf("%q: byte %#x in the header", name, c)
			}
		}
	}
}

// lastBytes is the byte count on the last request line.
func (e *env) lastBytes(t *testing.T) int {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(e.log.String()), "\n")
	var l struct {
		Msg   string
		Bytes *int
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &l); err != nil || l.Msg != "request" || l.Bytes == nil {
		t.Fatalf("the last line is no request with a byte count: %s", lines[len(lines)-1])
	}
	return *l.Bytes
}

// faults returns the log without the request lines.
func (e *env) faults() []string {
	var out []string
	for l := range strings.Lines(e.log.String()) {
		if !strings.Contains(l, `"msg":"request"`) {
			out = append(out, l)
		}
	}
	return out
}

// TestFaultIsLogged: the cause is in the log under the request ID, without the
// path (E02-REQ-20).
func TestFaultIsLogged(t *testing.T) {
	denied := errors.New("read: input/output error")
	for name, set := range map[string]func(*env){
		"open":       func(e *env) { e.err = denied },
		"first read": func(e *env) { e.open = func() *fsroot.Contents { return e.contents(iotest.ErrReader(denied), 10) } },
	} {
		for _, method := range []string{"GET", "HEAD"} {
			e := newEnv(t)
			set(e)
			link := e.link(t, "media", "secret-name.jpg")
			rec := e.do(method, "/f/"+link, nil)
			want404(t, name, rec)
			e.wantNoLink(t, name, link)
			if name == "first read" {
				e.wantClosed(t, method+" "+name)
			}
			got := e.faults()
			if len(got) != 1 || !strings.Contains(got[0], `"level":"ERROR","msg":"linked file could not be read","request_id":"`) || !strings.Contains(got[0], `"error":"read: input/output error"}`) || strings.Contains(e.log.String(), "secret") {
				t.Errorf("%s: log %s", name, &e.log)
			}
			_, id, _ := strings.Cut(got[0], `"request_id":"`)
			if id, _, _ = strings.Cut(id, `"`); strings.Count(e.log.String(), id) != 2 {
				t.Errorf("%s: the cause is not under the request's ID: %s", name, &e.log)
			}
		}
	}
	// A file that is not there is no fault.
	e := newEnv(t)
	want404(t, "missing", e.get(e.link(t, "media", "none.jpg")))
	if got := e.faults(); len(got) != 0 {
		t.Errorf("a missing file is logged: %q", got)
	}
}

// TestContents: whatever the reader gives at once, the client gets the size
// that was there at the start, and never a shorter file that looks complete.
func TestContents(t *testing.T) {
	long := strings.Repeat("0123456789", 20_000)
	for name, c := range map[string]struct {
		read io.Reader
		size int
		want string // empty if the connection must break
	}{
		"empty":            {strings.NewReader(""), 0, ""},
		"long":             {strings.NewReader(long), len(long), long},
		"byte by byte":     {iotest.OneByteReader(strings.NewReader("hello")), 5, "hello"},
		"end with data":    {iotest.DataErrReader(strings.NewReader(long)), len(long), long},
		"grew meanwhile":   {strings.NewReader(long), 100_000, long[:100_000]},
		"empty, then grew": {strings.NewReader("x"), 0, ""},
		"shrank":           {strings.NewReader(long[:100_000]), len(long), ""},
		"fails later":      {io.MultiReader(strings.NewReader(long), iotest.ErrReader(errors.New("read: input/output error"))), len(long) + 1, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.open = func() *fsroot.Contents { return e.contents(c.read, c.size) }
			srv := httptest.NewServer(e.h)
			defer srv.Close()
			link := e.link(t, "media", "a.jpg")
			resp, err := srv.Client().Get(srv.URL + "/f/" + link)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			got, err := io.ReadAll(resp.Body)
			breaks := c.want == "" && c.size > 0
			if resp.StatusCode != 200 || resp.ContentLength != int64(c.size) || (err != nil) != breaks || !breaks && string(got) != c.want {
				t.Errorf("%d, %d bytes of %d, %v", resp.StatusCode, len(got), resp.ContentLength, err)
			}
			srv.Close() // the log is complete now
			e.wantNoLink(t, name, link)
			e.wantClosed(t, name)
			if n := len(e.faults()); (n == 1) != breaks {
				t.Errorf("%d faults in the log: %s", n, &e.log)
			}
		})
	}
}

// TestForgedAddress: only a trusted proxy may say where a request comes from
// (E02-REQ-21, INV-10, threat S1).
func TestForgedAddress(t *testing.T) {
	var got, login string
	e := newEnv(t, authz.Route{Method: "GET", Pattern: "/f/{link}/source", Access: authz.ViewingLink,
		Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = identity.SourceIP(r)
			login, _ = identity.Login(r)
		})})
	for peer, want := range map[string]string{"127.0.0.1:1000": "1.2.3.4 alice", "127.0.0.3:1000": "127.0.0.3 ", "10.0.0.5:1000": "10.0.0.5 "} {
		for _, header := range []string{"X-Forwarded-For", "X_Forwarded_For"} {
			got, login = "", ""
			r := httptest.NewRequest("GET", "/f/"+e.link(t, "media", "a.jpg")+"/source", nil)
			r.RemoteAddr = peer
			r.Header = http.Header{header: {"1.2.3.4"}, "Tailscale-User-Login": {"alice"}}
			e.h.ServeHTTP(httptest.NewRecorder(), r)
			if header == "X_Forwarded_For" && strings.HasPrefix(want, "1.2.3.4") {
				continue // the proxy never spells it so
			}
			if got+" "+login != want {
				t.Errorf("%s from %s: source %q, want %q", header, peer, got+" "+login, want)
			}
		}
	}
	if !strings.Contains(e.log.String(), `"route":"GET /f/{link}/source"`) {
		t.Errorf("the log lacks the route: %s", &e.log)
	}
}
