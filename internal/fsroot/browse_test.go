package fsroot_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/config"
	"github.com/zttimmerman/shelf/internal/content"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/state"
	"github.com/zttimmerman/shelf/internal/viewlink"
	"github.com/zttimmerman/shelf/internal/web"
)

// These tests send requests through the app's own handler to real folders. They
// are here because lint lets only this directory make files.

const secret = "s3cr3t-m4rker"

// browser returns a function that opens a path as a login. alice may see media
// and private, which sit side by side in base; bob only media.
func browser(t *testing.T, base string) func(login, path string) (int, string) {
	t.Helper()
	open, _, _ := listeners(t, base)
	return open
}

// listeners is browser, a function that sends a GET to the files listener, and
// Shelf's state directory.
func listeners(t *testing.T, base string) (open func(login, path string) (int, string), files func(path string) *httptest.ResponseRecorder, own string) {
	t.Helper()
	c, err := config.Parse(strings.NewReader(fmt.Sprintf(`
host = "shelf.example.ts.net"
auth_mode = "tailscale"
trusted_proxies = ["127.0.0.1"]
files_port = 8443
[groups]
admins = ["alice"]
family = ["bob"]
[[folder]]
name = "media"
path = "%[1]s/media"
[[folder]]
name = "private"
path = "%[1]s/private"
[[rules]]
group = "admins"
folder = "media"
access = "view"
[[rules]]
group = "admins"
folder = "private"
access = "view"
[[rules]]
group = "family"
folder = "media"
access = "view"
`, base)))
	if err != nil {
		t.Fatal(err)
	}
	var folders []fsroot.Folder
	for _, f := range c.Folders {
		folders = append(folders, fsroot.Folder{Name: f.Name, Path: f.Path})
	}
	own = t.TempDir()
	roots, problems := fsroot.Open(filepath.Join(own, "shelf.toml"), own, folders)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	t.Cleanup(func() { _ = roots.Close() })
	log := reqlog.New(io.Discard)
	sessions := session.NewStore(time.Now)
	links := viewlink.New(sessions)
	thumbs := state.NewThumbs(own, log)
	t.Cleanup(thumbs.Close)
	f, err := content.Handler(content.Options{Trusted: c.TrustedProxies, Links: links, Files: roots, Log: log,
		Thumbs: thumbs, WriteLimit: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	f = reqlog.Middleware(log, "files", content.ErrorPage, f)
	h, err := web.Handler(web.Options{Config: c, Sessions: sessions, Links: links, Folders: roots, Log: log,
		Audit: func(audit.Entry) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	h = reqlog.Middleware(log, "app", web.ErrorPage, h)
	open = func(login, path string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:1000"
		r.Header.Set("Tailscale-User-Login", login)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	files = func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	return open, files, own
}

func do(t *testing.T, errs ...error) {
	t.Helper()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestBrowseRealFolders(t *testing.T) {
	base := t.TempDir()
	media, private := filepath.Join(base, "media"), filepath.Join(base, "private")
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	do(t,
		os.MkdirAll(filepath.Join(media, "2024", "trip"), 0o700),
		os.MkdirAll(filepath.Join(private, "sub", secret), 0o700),
		os.WriteFile(filepath.Join(media, "2024", "a.jpg"), make([]byte, 1500), 0o600),
		os.Chtimes(filepath.Join(media, "2024", "a.jpg"), old, old),
		os.WriteFile(filepath.Join(media, "<img src=x onerror=alert(1)>.jpg"), nil, 0o600),
		os.WriteFile(filepath.Join(private, secret), []byte(secret), 0o600),
		os.Symlink("../private", filepath.Join(media, "to-private")),
		os.Symlink("/etc", filepath.Join(media, "to-etc")),
		os.Symlink("2024/trip", filepath.Join(media, "to-trip")),
		syscall.Mkfifo(filepath.Join(media, "fifo"), 0o600),
	)
	open := browser(t, base)

	for _, login := range []string{"alice", "bob"} {
		code, body := open(login, "/browse/media")
		for _, want := range []string{
			`<td><a href="/browse/media/2024">2024</a></td><td>folder</td><td></td>`,
			`<td><a href="/browse/media/to-trip">to-trip</a></td><td>folder</td>`,
			`<td><a href="/view/media/%3Cimg%20src=x%20onerror=alert%281%29%3E.jpg">&lt;img src=x onerror=alert(1)&gt;.jpg</a></td><td>file</td><td>0 B</td>`,
			`<td>to-private</td><td>link</td><td></td><td></td></tr>`, // nothing about the target
			`<td>to-etc</td><td>link</td><td></td><td></td></tr>`,
			`<td>fifo</td><td>other</td><td></td>`,
		} {
			if code != 200 || !strings.Contains(body, want) {
				t.Errorf("%s: %d, no %s in\n%s", login, code, want, body)
			}
		}
		if strings.Contains(body, secret) {
			t.Errorf("%s: the listing shows what a link leads to", login)
		}
	}
	code, body := open("bob", "/browse/media/2024")
	if want := `<td><a href="/view/media/2024/a.jpg">a.jpg</a></td><td>file</td><td>1.5 kB</td><td><time datetime="2001-02-03T04:05:06Z">2001-02-03 04:05 UTC</time></td>`; code != 200 || !strings.Contains(body, want) {
		t.Errorf("%d, no %s in\n%s", code, want, body)
	}

	if code, body := open("alice", "/browse/private/sub"); code != 200 || !strings.Contains(body, secret) {
		t.Errorf("alice in her own folder: %d", code)
	}
	for _, p := range []string{
		"private", "private/sub", "private/sub/" + secret, // not bob's
		"media/to-private", "media/to-private/sub", "media/to-etc", "media/to-etc/ssl",
		"media/fifo", "media/2024/a.jpg", "media/none", "media/", "media/2024/", "media//2024",
		"media/..", "media/%2e%2e", "media/%2e%2e/private", "media/%252e%252e", "media/%252e%252e/private", "media/../private",
		"media/..%2fprivate", "media/%2fetc", "media/2024%2f..%2f..%2fprivate", "media/..%5cprivate", "media/2024%00",
		"media/%c0%ae%c0%ae/private", "media/%EF%BC%8E%EF%BC%8E/private", "media/%E2%80%A5/private",
	} {
		if code, body := open("bob", "/browse/"+p); code != 404 || strings.Contains(body, secret) {
			t.Errorf("bob opens %s: %d", p, code)
		}
	}
}

// TestBrowseManyFiles is OKR-5's folder size. The author times the real one.
func TestBrowseManyFiles(t *testing.T) {
	base := t.TempDir()
	do(t, os.Mkdir(filepath.Join(base, "media"), 0o700), os.Mkdir(filepath.Join(base, "private"), 0o700))
	for i := range 1000 {
		do(t, os.WriteFile(filepath.Join(base, "media", fmt.Sprintf("photo-%04d.jpg", i)), nil, 0o600))
	}
	open := browser(t, base)
	begin := time.Now()
	code, body := open("alice", "/browse/media?sort=size&dir=desc")
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("1,000 files took %s, want 2 s at most", d)
	}
	if n := strings.Count(body, "<td>file</td>"); code != 200 || n != 1000 {
		t.Errorf("%d, %d files listed", code, n)
	}
	if n := strings.Count(body, "/thumb\""); n != 1000 {
		t.Errorf("%d thumbnails, want 1,000", n)
	}
}

// TestBrowseNamesOnly: a folder that Shelf can read but not enter shows its
// names, and the page and the search say that something is missing.
func TestBrowseNamesOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	base := t.TempDir()
	closed := filepath.Join(base, "media", "closed")
	do(t,
		os.Mkdir(filepath.Join(base, "private"), 0o700),
		os.MkdirAll(filepath.Join(closed, "sub"), 0o700),
		os.WriteFile(filepath.Join(closed, "a.jpg"), []byte("x"), 0o600),
		os.Symlink("closed/a.jpg", filepath.Join(base, "media", "to-photo")),
		os.Chmod(closed, 0o444), // #nosec G302 -- a directory, closed on purpose
	)
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) }) // #nosec G302 -- a directory, so the test can clean up
	open := browser(t, base)
	for path, want := range map[string][]string{
		"/browse/media/closed": {
			`<td>a.jpg</td><td>unknown</td><td></td><td></td></tr>`,
			`<td>sub</td><td>unknown</td><td></td><td></td></tr>`,
			"Some entries could not be read",
		},
		"/browse/media":          {`<td>to-photo</td><td>link</td><td></td><td></td></tr>`, "Some entries could not be read"},
		"/search/media?q=to-pho": {"No names found", "Some folders or links could not be read"},
	} {
		code, body := open("alice", path)
		for _, w := range want {
			if code != 200 || !strings.Contains(body, w) {
				t.Errorf("%s: %d, no %s in\n%s", path, code, w, body)
			}
		}
	}
}

// TestSearchRealFolders: a search finds what is in the folder, at any depth,
// and nothing else (threats T1, T2, I1, I5).
func TestSearchRealFolders(t *testing.T) {
	base := t.TempDir()
	media, private := filepath.Join(base, "media"), filepath.Join(base, "private")
	do(t,
		os.MkdirAll(filepath.Join(media, "2024", "trip", "Beach"), 0o700),
		os.MkdirAll(filepath.Join(private, "beach-"+secret), 0o700),
		os.WriteFile(filepath.Join(media, "2024", "trip", "Beach", "beach.jpg"), nil, 0o600),
		os.WriteFile(filepath.Join(media, "<img src=x onerror=alert(1)>.jpg"), nil, 0o600),
		os.WriteFile(filepath.Join(private, "beach-"+secret, "beach.jpg"), nil, 0o600),
		os.Symlink("../private", filepath.Join(media, "beach-private")),
		os.Symlink("../private", filepath.Join(media, "other")),
		os.Symlink("/etc", filepath.Join(media, "beach-etc")),
		os.Symlink("/etc", filepath.Join(media, "2024", "etc")),
		os.Symlink(".", filepath.Join(media, "beach-loop")),
	)
	open := browser(t, base)
	const (
		folder = `<tr><td><a href="/browse/media/2024/trip/Beach">Beach</a></td><td>folder</td><td><a href="/browse/media/2024/trip">media/2024/trip</a></td></tr>`
		file   = `<tr><td><a href="/view/media/2024/trip/Beach/beach.jpg">beach.jpg</a></td><td>file</td><td><a href="/browse/media/2024/trip/Beach">media/2024/trip/Beach</a></td></tr>`
		loop   = `<tr><td><a href="/browse/media/beach-loop">beach-loop</a></td><td>folder</td><td><a href="/browse/media">media</a></td></tr>`
		markup = `<tr><td><a href="/view/media/%3Cimg%20src=x%20onerror=alert%281%29%3E.jpg">&lt;img src=x onerror=alert(1)&gt;.jpg</a></td><td>file</td><td><a href="/browse/media">media</a></td></tr>`
	)
	for _, c := range []struct {
		path string
		want []string
	}{
		{"media?q=beach", []string{loop, folder, file}},
		{"media?q=+BEACH%20", []string{loop, folder, file}},
		{"media/2024?q=beach", []string{folder, file}},
		{"media/2024/trip/Beach?q=beach", []string{file}},
		{"media?q=beach.jpg", []string{file}},
		{"media?q=onerror", []string{markup}},
		{"media?q=passwd", nil}, // in /etc
		{"media?q=" + secret, nil},
	} {
		code, body := open("bob", "/search/"+c.path)
		var got []string
		for l := range strings.Lines(body) {
			if strings.HasPrefix(l, `<tr><td class="pic">`) {
				_, rest, _ := strings.Cut(l, "</td>") // the picture
				got = append(got, "<tr>"+strings.TrimSpace(rest))
			}
		}
		if code != 200 || !slices.Equal(got, c.want) || strings.Contains(body, "Partial") {
			t.Errorf("%s: %d, rows\n%s\nwant\n%s", c.path, code, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}

	if code, body := open("alice", "/search/private?q=beach"); code != 200 || strings.Count(body, `<tr><td class="pic">`) != 2 {
		t.Errorf("alice in her own folder: %d", code)
	}
	for _, p := range []string{
		"private", "private/beach-" + secret, "none", // not bob's
		"media/other", "media/beach-private", "media/beach-etc", "media/2024/etc", "media/2024/etc/ssl",
		"media/2024/trip/Beach/beach.jpg", "media/none", "media/", "media/2024/", "media//2024",
		"media/..", "media/%2e%2e", "media/%2e%2e/private", "media/%252e%252e", "media/%252e%252e/private", "media/../private",
		"media/..%2fprivate", "media/%2fetc", "media/2024%2f..%2f..%2fprivate", "media/..%5cprivate", "media/2024%00",
		"media/%c0%ae%c0%ae/private", "media/%EF%BC%8E%EF%BC%8E/private", "media/%E2%80%A5/private",
	} {
		if code, body := open("bob", "/search/"+p+"?q=beach"); code != 404 || strings.Contains(body, secret) {
			t.Errorf("bob searches %s: %d", p, code)
		}
	}
}

func TestSearchManyMatches(t *testing.T) {
	base := t.TempDir()
	do(t, os.Mkdir(filepath.Join(base, "private"), 0o700))
	for i := range 2000 {
		dir := filepath.Join(base, "media", fmt.Sprint(i%4))
		do(t, os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, fmt.Sprintf("photo-%04d.jpg", i)), nil, 0o600))
	}
	open := browser(t, base)
	for query, want := range map[string]int{"photo": 500, "photo-1": 500, "photo-01": 100} {
		code, body := open("alice", "/search/media?q="+query)
		partial := strings.Contains(body, "Partial results: the search stopped at 500 results.")
		if n := strings.Count(body, "<td>file</td>"); code != 200 || n != want || partial != (want == 500) {
			t.Errorf("%s: %d, %d results, partial %v", query, code, n, partial)
		}
	}
}
