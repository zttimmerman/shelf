package fsroot_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/config"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/web"
)

// These tests send requests through the app's own handler to real folders. They
// are here because lint lets only this directory make files.

const secret = "s3cr3t-m4rker"

// browser returns a function that opens a path as a login. alice may see media
// and private, which sit side by side in base; bob only media.
func browser(t *testing.T, base string) func(login, path string) (int, string) {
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
	own := t.TempDir()
	roots, problems := fsroot.Open(filepath.Join(own, "shelf.toml"), own, folders)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	t.Cleanup(func() { _ = roots.Close() })
	log := reqlog.New(io.Discard)
	h, err := web.Handler(web.Options{Config: c, Sessions: session.NewStore(time.Now), Folders: roots, Log: log,
		Audit: func(audit.Entry) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	h = reqlog.Middleware(log, "app", web.ErrorPage, h)
	return func(login, path string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:1000"
		r.Header.Set("Tailscale-User-Login", login)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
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
			`<td>&lt;img src=x onerror=alert(1)&gt;.jpg</td><td>file</td><td>0 B</td>`,
			`<tr><td>to-private</td><td>link</td><td></td><td></td></tr>`, // nothing about the target
			`<tr><td>to-etc</td><td>link</td><td></td><td></td></tr>`,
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
	if want := `<td>a.jpg</td><td>file</td><td>1.5 kB</td><td><time datetime="2001-02-03T04:05:06Z">2001-02-03 04:05 UTC</time></td>`; code != 200 || !strings.Contains(body, want) {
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
}
