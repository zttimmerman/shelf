package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/viewlink"
	"github.com/zttimmerman/shelf/web/pagecheck"
)

const (
	alice  = "alice@example.com"  // admins
	bob    = "bob@example.com"    // family
	carol  = "carol@example.com"  // in no group
	dave   = "dave@example.com"   // admins and family
	erin   = "erin@example.com"   // in a group with no rule
	markup = "<script>x</script>" // admins
	odd    = "<script>a?b#c%41&d" // a folder name
	client = "100.64.0.1"
)

// rules is the AD-3 sample, plus the accounts and folders above. The folders
// are not in name order.
const rules = `
[groups]
admins = ["` + alice + `", "` + dave + `", "` + markup + `"]
family = ["` + bob + `", "` + dave + `"]
idle = ["` + erin + `"]

[[folder]]
name = "private"
path = "/data/private"
[[folder]]
name = "media"
path = "/data/media"
[[folder]]
name = "kids"
path = "/data/kids"
[[folder]]
name = "` + odd + `"
path = "/data/odd"

[[rules]]
group = "admins"
folder = "` + odd + `"
access = "view"
[[rules]]
group = "admins"
folder = "media"
access = "modify"
[[rules]]
group = "admins"
folder = "private"
access = "view"
[[rules]]
group = "family"
folder = "media"
access = "view"
[[rules]]
group = "family"
folder = "kids"
access = "modify"
`

// env is the app listener's handler as Shelf runs it, on a fake clock.
type env struct {
	h        http.Handler
	sessions *session.Store
	links    *viewlink.Links
	clock    time.Time
	reads    int // of the clock by the store
	log      bytes.Buffer
	entries  []audit.Entry
	auditErr error
	files    fakeLister
}

// fakeLister lists what it is given and notes every call.
type fakeLister struct {
	dirs    map[string][]fsroot.Entry // by folder and path, as "media/a/b" or "media/."
	regular []string                  // the files that open, as "media/a/b.jpg"
	open    int                       // how many of them are open
	err     error
	calls   []string

	// A listing has the entries in dirs, and the rest from listing. A search
	// finds what is in found that matches. during is called first, if set, and
	// can end either with an error.
	listing fsroot.Listing
	found   fsroot.Found
	during  func(context.Context) error
	limit   int // the last call's
}

func (f *fakeLister) Search(ctx context.Context, folder, path string, limit int, match func(string) bool) (fsroot.Found, error) {
	f.calls = append(f.calls, "search "+folder+"/"+path)
	f.limit = limit
	if _, ok := f.dirs[folder+"/"+path]; !ok && path != "." {
		return fsroot.Found{}, fsroot.ErrNotFound
	}
	out := f.found
	out.Matches = nil
	for _, m := range f.found.Matches {
		if match(m.Name) {
			out.Matches = append(out.Matches, m)
		}
	}
	if f.during != nil {
		return out, f.during(ctx)
	}
	return out, f.err
}

func (f *fakeLister) Open(folder, path string) (*fsroot.Contents, error) {
	f.calls = append(f.calls, "open "+folder+"/"+path)
	switch {
	case f.err != nil:
		return nil, f.err
	case !slices.Contains(f.regular, folder+"/"+path):
		return nil, fsroot.ErrNotFound
	}
	f.open++
	return &fsroot.Contents{ReadSeekCloser: closer{f}}, nil
}

// closer is the contents of a file that no page may read.
type closer struct{ f *fakeLister }

func (closer) Read([]byte) (int, error) { panic("the app listener reads a file's contents") }
func (closer) Seek(int64, int) (int64, error) {
	panic("the app listener seeks in a file")
}
func (c closer) Close() error { c.f.open--; return nil }

func (f *fakeLister) List(ctx context.Context, folder, path string, limit int) (fsroot.Listing, error) {
	f.limit = limit
	f.calls = append(f.calls, folder+"/"+path)
	list, ok := f.dirs[folder+"/"+path]
	switch {
	case f.err != nil:
		return fsroot.Listing{}, f.err
	case !ok && path != ".": // every top is there
		return fsroot.Listing{}, fsroot.ErrNotFound
	}
	out := f.listing
	out.Entries = slices.Clone(list)
	if f.during != nil {
		return out, f.during(ctx)
	}
	return out, nil
}

func newEnv(t *testing.T, extra string, routes ...authz.Route) *env {
	t.Helper()
	e := &env{clock: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
	e.sessions = session.NewStore(func() time.Time { e.reads++; return e.clock })
	e.links = viewlink.New(e.sessions)
	log := reqlog.New(&e.log)
	c := parse(t, extra+rules)
	o := Options{Config: c, Sessions: e.sessions, Links: e.links, Folders: &e.files, Log: log, Audit: func(x audit.Entry) error {
		if e.auditErr != nil {
			return e.auditErr
		}
		e.entries = append(e.entries, x)
		return nil
	}}
	h, err := Handler(o)
	if len(routes) > 0 { // test-only routes, behind the same authorizer
		g := Routes(o)
		for _, r := range routes {
			g.Add(r)
		}
		h, err = g.Handler()
	}
	if err != nil {
		t.Fatal(err)
	}
	e.h = reqlog.Middleware(log, "app", ErrorPage, h)
	return e
}

// request is a request through the trusted proxy, unless peer says otherwise.
type request struct {
	method, path string // GET and / if empty
	login        string // no header if empty
	cookie       string // no cookie if empty
	peer         string
	header       http.Header
	ctx          context.Context // the background one if nil
}

func (e *env) do(q request) *httptest.ResponseRecorder {
	if q.method == "" {
		q.method = http.MethodGet
	}
	if q.path == "" {
		q.path = "/"
	}
	if q.peer == "" {
		q.peer = "127.0.0.1:1000"
	}
	r := httptest.NewRequest(q.method, "http://shelf.example.ts.net"+q.path, nil)
	r.RemoteAddr = q.peer
	r.Header.Set("X-Forwarded-For", client)
	if q.login != "" {
		r.Header.Set("Tailscale-User-Login", q.login)
	}
	for k, v := range q.header {
		r.Header[k] = v
	}
	if q.cookie != "" {
		r.AddCookie(session.Session{ID: q.cookie}.Cookie())
	}
	if q.ctx != nil {
		r = r.WithContext(q.ctx)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

// lastID is the request ID in the last request line of the log.
func (e *env) lastID(t *testing.T) string {
	t.Helper()
	var l struct {
		ID string `json:"request_id"`
	}
	lines := strings.Split(strings.TrimSpace(e.log.String()), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &l); err != nil || l.ID == "" {
		t.Fatalf("no request ID in the log's last line: %v", err)
	}
	return l.ID
}

// sessionCookie returns the session ID the response sets, or "".
func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	set := rec.Header().Values("Set-Cookie")
	if len(set) == 0 {
		return ""
	}
	id, ok := strings.CutSuffix(strings.TrimPrefix(set[0], "__Host-session="), "; Path=/; HttpOnly; Secure; SameSite=Lax")
	if len(set) != 1 || !ok || len(id) != 43 {
		t.Fatalf("Set-Cookie is not one 256-bit session cookie with the INV-08 attributes: %d headers", len(set))
	}
	return id
}

// signIn returns a new session's ID.
func (e *env) signIn(t *testing.T, login string) string {
	t.Helper()
	rec := e.do(request{login: login})
	id := sessionCookie(t, rec)
	if rec.Code != 200 || id == "" {
		t.Fatalf("%s did not sign in: %d", login, rec.Code)
	}
	return id
}

func wantErrorPage(t *testing.T, rec *httptest.ResponseRecorder, status int, id string) {
	t.Helper()
	body := rec.Body.String()
	if rec.Code != status || !strings.Contains(body, http.StatusText(status)) || !strings.Contains(body, id) {
		t.Errorf("want the %d page with request ID %s, got %d %s", status, id, rec.Code, body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("error page: Content-Type %q", ct)
	}
	if p := pagecheck.Check(body); len(p) > 0 {
		t.Errorf("error page: %q", p)
	}
}

// wantEntries checks the audit entries since the last call, given as
// "sub result source_ip".
func (e *env) wantEntries(t *testing.T, want ...string) {
	t.Helper()
	var got []string
	for _, x := range e.entries {
		got = append(got, x.Subject+" "+x.Result+" "+x.SourceIP)
		if x.RequestID == "" || x.Action != "sign-in" || x.Root != "" || x.Path != "" {
			t.Errorf("entry %+v", x)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("audit entries %q, want %q", got, want)
	}
	e.entries = nil
}

func TestSignIn(t *testing.T) {
	e := newEnv(t, "")
	id := e.signIn(t, alice)
	if e.entries[0].RequestID != e.lastID(t) {
		t.Error("the audit entry has another request ID than the log")
	}
	e.wantEntries(t, alice+" ok "+client)

	// The session goes on: no new cookie, no new entry.
	for range 3 {
		rec := e.do(request{login: alice, cookie: id})
		if rec.Code != 200 || sessionCookie(t, rec) != "" {
			t.Errorf("active session: %d, new cookie %v", rec.Code, sessionCookie(t, rec) != "")
		}
	}
	e.wantEntries(t)

	e.clock = e.clock.Add(time.Hour)
	rec := e.do(request{login: alice, cookie: id})
	if next := sessionCookie(t, rec); rec.Code != 200 || next == "" || next == id {
		t.Errorf("after the idle limit: %d, want a new session and no prompt", rec.Code)
	}
	e.wantEntries(t, alice+" ok "+client)
}

func TestRefusedIdentities(t *testing.T) {
	login := func(v ...string) http.Header { return http.Header{"Tailscale-User-Login": v} }
	const peer, wantPeer = "127.0.0.2:1000", "127.0.0.2"
	for _, c := range []struct {
		name  string
		q     request
		entry string
	}{
		{"unlisted", request{login: carol}, carol + " refused " + client},
		{"shared-in tailnet", request{login: "alice@other.example"}, "alice@other.example refused " + client},
		{"other case", request{login: "Alice@example.com"}, "Alice@example.com refused " + client},
		{"group name", request{login: "admins"}, "admins refused " + client},
		{"no header", request{}, " refused " + client},
		{"empty header", request{header: login("")}, " refused " + client},
		{"two headers", request{header: login(alice, alice)}, " refused " + client},
		{"malformed", request{header: login(alice + "\x7f")}, " refused " + client},
		{"underscores", request{header: http.Header{"Tailscale_user_login": {alice}}}, " refused " + client},
		{"untrusted peer", request{login: alice, peer: peer}, " refused " + wantPeer},
		{"untrusted peer, forged address", request{login: alice, peer: peer, header: http.Header{"X-Forwarded-For": {"1.2.3.4"}}}, " refused " + wantPeer},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, "")
			// With and without the cookie of alice's session, and on each kind
			// of route.
			for _, path := range []string{"/", "/browse/media", "/browse/none"} {
				for _, cookie := range []string{"", e.signIn(t, alice)} {
					e.entries = nil
					q := c.q
					q.path, q.cookie = path, cookie
					rec := e.do(q)
					wantErrorPage(t, rec, 403, e.lastID(t))
					if sessionCookie(t, rec) != "" {
						t.Error("a refusal set a cookie")
					}
					e.wantEntries(t, c.entry)
					if _, ok := e.sessions.Resume(cookie, alice); ok {
						t.Error("alice's session outlived a request that was not hers")
					}
				}
			}
		})
	}
}

func TestIdentityChange(t *testing.T) {
	e := newEnv(t, "")
	old := e.signIn(t, alice)
	e.entries = nil
	rec := e.do(request{login: bob, cookie: old})
	id := sessionCookie(t, rec)
	if body := rec.Body.String(); rec.Code != 200 || id == "" || id == old || !strings.Contains(body, bob) || strings.Contains(body, alice) {
		t.Errorf("not served as bob: %d %s", rec.Code, rec.Body)
	}
	e.wantEntries(t, bob+" ok "+client)
	if _, ok := e.sessions.Resume(old, alice); ok {
		t.Error("alice's session did not end")
	}
	// Bob's request must not reach what only alice may see.
	if rec := e.do(request{login: bob, cookie: e.signIn(t, alice), path: "/browse/private"}); rec.Code != 404 {
		t.Errorf("bob with alice's cookie: %d for alice's folder", rec.Code)
	}
}

func TestFixation(t *testing.T) {
	e := newEnv(t, "")
	chosen := strings.Repeat("A", 43)
	for range 2 {
		rec := e.do(request{login: alice, cookie: chosen})
		if id := sessionCookie(t, rec); id == "" || id == chosen {
			t.Error("the chosen session ID was not replaced")
		}
		if _, ok := e.sessions.Resume(chosen, alice); ok {
			t.Error("the chosen session ID became valid")
		}
	}
}

// TestCrossSiteLoad: a page on another site must not make a listed user's
// browser sign in, except by a link that opens Shelf.
func TestCrossSiteLoad(t *testing.T) {
	for _, c := range []struct {
		site, dest string
		ok         bool
	}{
		{"cross-site", "image", false},
		{"cross-site", "empty", false}, // fetch
		{"cross-site", "iframe", false},
		{"cross-site", "", false},
		{"cross-site", "document", true}, // a link
		{"same-origin", "empty", true},
		{"same-site", "image", true},
		{"none", "document", true}, // typed in
		{"", "", true},             // not a browser
	} {
		t.Run(c.site+" "+c.dest, func(t *testing.T) {
			e := newEnv(t, "")
			h := http.Header{}
			if c.site != "" {
				h.Set("Sec-Fetch-Site", c.site)
			}
			if c.dest != "" {
				h.Set("Sec-Fetch-Dest", c.dest)
			}
			rec := e.do(request{login: alice, header: h})
			if c.ok {
				if rec.Code != 200 || sessionCookie(t, rec) == "" {
					t.Errorf("did not sign in: %d", rec.Code)
				}
				e.wantEntries(t, alice+" ok "+client)
				return
			}
			wantErrorPage(t, rec, 403, e.lastID(t))
			if sessionCookie(t, rec) != "" || e.reads != 0 {
				t.Error("a session was created")
			}
			e.wantEntries(t)
			// An active session is not affected.
			if rec := e.do(request{login: alice, cookie: e.signIn(t, alice), header: h}); rec.Code != 200 {
				t.Errorf("with an active session: %d", rec.Code)
			}
		})
	}
}

func TestAuditFailure(t *testing.T) {
	e := newEnv(t, "")
	e.auditErr = errors.New("disk on fire")
	rec := e.do(request{login: alice})
	id := e.lastID(t)
	wantErrorPage(t, rec, 500, id)
	// Create reads the clock. Resume, with no session to find, does not.
	if e.reads != 0 {
		t.Error("a session was created with no audit entry")
	}
	if sessionCookie(t, rec) != "" || strings.Contains(rec.Body.String(), "fire") {
		t.Errorf("cookie or detail in the answer: %s", rec.Body)
	}
	if !strings.Contains(e.log.String(), `"request_id":"`+id+`","error":"disk on fire"`) {
		t.Errorf("the log lacks the cause under the request ID: %s", &e.log)
	}
	wantErrorPage(t, e.do(request{login: carol}), 403, e.lastID(t))
}

var folderLinkRe = regexp.MustCompile(`<a href="(/browse/[^"]*)">`)

// folderLinks returns the paths a page's folder links open.
func folderLinks(body string) []string {
	var out []string
	for _, m := range folderLinkRe.FindAllStringSubmatch(body, -1) {
		out = append(out, html.UnescapeString(m[1]))
	}
	return out
}

func TestHomeListsPermittedFolders(t *testing.T) {
	for login, want := range map[string][]string{
		alice: {"private", "media", odd},
		bob:   {"media", "kids"},
		dave:  {"private", "media", "kids", odd},
		erin:  nil,
	} {
		e := newEnv(t, "")
		rec := e.do(request{login: login})
		var got []string
		for _, link := range folderLinks(rec.Body.String()) {
			name, err := url.PathUnescape(strings.TrimPrefix(link, "/browse/"))
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, name)
			if rec := e.do(request{login: login, path: link}); rec.Code != 200 {
				t.Errorf("%s: the link %s answers %d", login, link, rec.Code)
			}
		}
		if rec.Code != 200 || !slices.Equal(got, want) {
			t.Errorf("%s: %d, folders %q, want %q", login, rec.Code, got, want)
		}
		if strings.Contains(rec.Body.String(), "No folders") != (want == nil) {
			t.Errorf("%s: wrong text about no folders: %s", login, rec.Body)
		}
	}
}

// TestHiddenFolderLooksMissing: the answers differ in the request ID only.
func TestHiddenFolderLooksMissing(t *testing.T) {
	e := newEnv(t, "")
	e.files.dirs = map[string][]fsroot.Entry{"private/sub": {{Name: "secret", Kind: fsroot.File}}}
	e.files.regular = []string{"private/a.jpg"}
	cookie := e.signIn(t, bob)
	var answers []string
	for _, path := range []string{
		"/browse/private", "/browse/undefined", "/browse/a%2Fb", "/browse/Media", "/none",
		"/browse/private/sub", "/browse/private/none", "/browse/private/%ff", "/browse/undefined/sub", // not bob's
		"/browse/media/none", "/browse/media/%ff", "/browse/media/", "/browse/media/a/../b", // bob's folder
		"/search/private?q=secret", "/search/undefined?q=secret", "/search/private/sub?q=secret", "/search/private?q=", "/search/private/%ff?q=x",
		"/search/media/none?q=x", "/search/media/%ff?q=x", "/search/media/?q=x", "/search/Media?q=x",
		"/view/private/a.jpg", "/view/undefined/a.jpg", "/view/Media/a.jpg", "/view/private/%ff", "/view/media", "/view/private",
		"/view/media/none.jpg", "/view/media/%ff", "/view/media/", "/view/media/a/../b", "/view/media/.",
	} {
		rec := e.do(request{login: bob, cookie: cookie, path: path})
		id := e.lastID(t)
		wantErrorPage(t, rec, 404, id)
		h, err := json.Marshal(rec.Header())
		if err != nil {
			t.Fatal(err)
		}
		answers = append(answers, string(h)+strings.ReplaceAll(rec.Body.String(), id, "ID"))
	}
	for _, a := range answers[1:] {
		if a != answers[0] {
			t.Errorf("answers differ:\n%s\n%s", answers[0], a)
		}
	}
	if want := []string{"media/none", "search media/none", "open media/none.jpg"}; !slices.Equal(e.files.calls, want) {
		t.Errorf("fsroot was asked for %q, want %q", e.files.calls, want)
	}
}

func TestMarkupIsEscaped(t *testing.T) {
	e := newEnv(t, "")
	home := e.do(request{login: markup}).Body.String()
	link := folderLinks(home)[2]
	folder := e.do(request{login: markup, path: link}).Body.String()
	for _, c := range []struct{ body, want string }{
		{home, "&lt;script&gt;x&lt;/script&gt;"},
		{home, "&lt;script&gt;a?b#c%41&amp;d"},
		{folder, "<h1>&lt;script&gt;a?b#c%41&amp;d</h1>"},
	} {
		if !strings.Contains(c.body, c.want) {
			t.Errorf("page lacks %s:\n%s", c.want, c.body)
		}
		if p := pagecheck.Check(c.body); len(p) > 0 {
			t.Errorf("page check: %q", p)
		}
	}
}

func TestHandlerFailures(t *testing.T) {
	const detail = "s3cr3t-m4rker"
	get := func(pattern string, h http.HandlerFunc) authz.Route {
		return authz.Route{Method: "GET", Pattern: pattern, Access: authz.SignedIn, Handler: h}
	}
	a := &auth{}
	e := newEnv(t, "",
		get("/panic", func(http.ResponseWriter, *http.Request) { panic(detail) }),
		get("/fail", func(w http.ResponseWriter, r *http.Request) { a.fail(w, r, "test failed", errors.New(detail)) }),
		get("/page", func(w http.ResponseWriter, r *http.Request) { a.page(w, r, "no-such-page", nil) }),
	)
	a.log = reqlog.New(&e.log)
	cookie := e.signIn(t, alice)
	for path, cause := range map[string]string{"/panic": `"panic_type":"string"`, "/fail": detail, "/page": "no-such-page"} {
		e.log.Reset()
		rec := e.do(request{login: alice, cookie: cookie, path: path})
		id := e.lastID(t)
		wantErrorPage(t, rec, 500, id)
		if strings.Contains(rec.Body.String(), detail) || strings.Contains(rec.Body.String(), "no-such-page") {
			t.Errorf("%s: a detail in the page: %s", path, rec.Body)
		}
		found := false
		for l := range strings.Lines(e.log.String()) {
			found = found || strings.Contains(l, cause) && strings.Contains(l, id)
		}
		if !found || strings.Contains(e.log.String(), cookie) {
			t.Errorf("%s: want the cause under the request ID, and no cookie: %s", path, &e.log)
		}
	}
}

// TestFolderAccess covers view and modify routes, and one whose path names no
// folder.
func TestFolderAccess(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	e := newEnv(t, "",
		authz.Route{Method: "GET", Pattern: "/v/{folder}", Access: authz.View, Handler: ok},
		authz.Route{Method: "GET", Pattern: "/m/{folder}", Access: authz.Modify, Handler: ok},
		authz.Route{Method: "GET", Pattern: "/v", Access: authz.View, Handler: ok},
		authz.Route{Method: "GET", Pattern: "/m", Access: authz.Modify, Handler: ok},
		authz.Route{Method: "GET", Pattern: "/other/{name}", Access: authz.View, Handler: ok},
	)
	for _, c := range []struct {
		login, path string
		status      int
	}{
		{bob, "/v/media", 204}, {bob, "/m/media", 404}, {bob, "/v/kids", 204}, {bob, "/m/kids", 204},
		{bob, "/v/private", 404}, {bob, "/m/private", 404},
		{alice, "/m/media", 204}, {alice, "/v/private", 204}, {alice, "/m/private", 404},
		{alice, "/v", 404}, {alice, "/m", 404}, {alice, "/other/media", 404},
		{erin, "/v/media", 404}, {carol, "/v/media", 403},
	} {
		if rec := e.do(request{login: c.login, path: c.path}); rec.Code != c.status {
			t.Errorf("%s %s: %d, want %d", c.login, c.path, rec.Code, c.status)
		}
	}
}

// TestChangeNeedsSessionToken checks the CSRF guard against real sessions.
func TestChangeNeedsSessionToken(t *testing.T) {
	ran := 0
	e := newEnv(t, "", authz.Route{Method: "POST", Pattern: "/m/{folder}", Access: authz.Modify, Change: true,
		Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran++ })})
	mine, other := e.sessions.Create(alice), e.sessions.Create(alice)
	for _, c := range []struct {
		name, cookie, token string
		status              int
	}{
		{"own token", mine.ID, mine.CSRF, 200},
		{"another session's token", mine.ID, other.CSRF, 403},
		{"the session ID", mine.ID, mine.ID, 403},
		{"no session yet", "", mine.CSRF, 403},
	} {
		ran = 0
		rec := e.do(request{method: "POST", path: "/m/media", login: alice, cookie: c.cookie,
			header: http.Header{"Origin": {"https://shelf.example.ts.net"}, http.CanonicalHeaderKey(CSRFHeader): {c.token}}})
		if rec.Code != c.status || (ran == 1) != (c.status == 200) {
			t.Errorf("%s: %d, handler ran %d times", c.name, rec.Code, ran)
		}
	}
}

// routeSamples is a request that alice may make for every registered route.
var routeSamples = map[string]string{
	"GET /{$}":                       "/",
	"GET /browse/{folder}":           "/browse/media",
	"GET /browse/{folder}/{path...}": "/browse/media/sub",
	"GET /healthz":                   "/healthz",
	"GET /search/{folder}":           "/search/media?q=x",
	"GET /search/{folder}/{path...}": "/search/media/sub?q=x",
	"GET /static/{name}":             "/static/shelf.css",
	"GET /view/{folder}/{path...}":   "/view/media/sub/a.jpg",
}

// TestEveryRoutePassesPageCheck requests every route. HTML that does not come
// from web.RenderPage fails the page check (INV-06).
func TestEveryRoutePassesPageCheck(t *testing.T) {
	e := newEnv(t, "")
	e.files.dirs = map[string][]fsroot.Entry{"media/sub": {{Name: "x", Kind: fsroot.Dir}}}
	e.files.regular = []string{"media/sub/a.jpg"}
	pages := 0
	for _, r := range Routes(Options{Config: parse(t, rules)}).Routes() {
		key := r.Method + " " + r.Pattern
		path, ok := routeSamples[key]
		if !ok {
			t.Errorf("route %s has no sample request", key)
			continue
		}
		rec := e.do(request{method: r.Method, path: path, login: alice})
		if rec.Code != 200 {
			t.Errorf("%s: %d", key, rec.Code)
		}
		// Result adds the type that net/http would guess.
		if strings.HasPrefix(rec.Result().Header.Get("Content-Type"), "text/html") {
			pages++
			if p := pagecheck.Check(rec.Body.String()); len(p) > 0 {
				t.Errorf("%s: %q", key, p)
			}
		}
	}
	if pages < 6 {
		t.Errorf("%d HTML pages checked, want the home, folder, subfolder, two search pages and the view at least", pages)
	}
}

// TestNoSecretsAfterSignIn uses the real audit writer (INV-14).
func TestNoSecretsAfterSignIn(t *testing.T) {
	var buf bytes.Buffer
	log := reqlog.New(&buf)
	w := audit.Open(t.TempDir(), log)
	defer func() { _ = w.Close() }()
	store := session.NewStore(time.Now)
	h, err := Handler(Options{Config: parse(t, rules), Sessions: store, Links: viewlink.New(store), Audit: w.Write, Folders: &fakeLister{regular: []string{"media/a.jpg"}}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{h: reqlog.Middleware(log, "app", ErrorPage, h)}
	id := e.signIn(t, alice)
	s, ok := store.Resume(id, alice)
	if !ok || s.CSRF == "" {
		t.Fatal("no session")
	}
	bodies := ""
	for _, q := range []request{
		{login: alice, cookie: id}, {login: alice, cookie: id, path: "/browse/media"}, {login: alice, cookie: id, path: "/browse/none"},
		{login: alice, cookie: id, path: "/search/media?q=x"}, {login: alice, cookie: id, path: "/view/media/a.jpg"},
		{login: alice, cookie: id, path: "/" + id}, {login: bob, cookie: id},
	} {
		bodies += e.do(q).Body.String()
	}
	if !strings.Contains(buf.String(), `"action":"sign-in"`) {
		t.Fatalf("no sign-in in the log: %s", &buf)
	}
	if link := linkOf(t, bodies); link == "" || strings.Contains(buf.String(), link[len(link)-12:]) || strings.Contains(buf.String(), s.Link) {
		t.Error("no viewing link on a page, or a part of one is in a log line")
	}
	for _, secret := range []string{id, s.CSRF, session.CookieName} {
		if strings.Contains(buf.String(), secret) || strings.Contains(bodies, secret) {
			t.Error("a session ID, CSRF token or cookie is in a log line or a page")
		}
	}
}
