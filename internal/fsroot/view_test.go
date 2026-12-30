package fsroot_test

import (
	"bytes"
	"encoding/hex"
	"html"
	"image"
	"image/jpeg"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/state"
)

// picture returns the path of the viewing link on a page, or "".
func picture(body string) string {
	m := regexp.MustCompile(`<img class="photo" src="https://shelf\.example\.ts\.net:8443(/f/[^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return m[1]
}

// TestViewRealFiles opens photos from a listing and from a search, and loads
// them on the files port. What may not be seen gives the same 404 as what is
// not there (threats T1, T2, I1).
func TestViewRealFiles(t *testing.T) {
	base := t.TempDir()
	media, private := filepath.Join(base, "media"), filepath.Join(base, "private")
	do(t,
		os.MkdirAll(filepath.Join(media, "2024", "dir.jpg"), 0o700),
		os.Mkdir(private, 0o700),
		os.WriteFile(filepath.Join(media, "2024", "a.jpg"), []byte("photo a"), 0o600),
		os.WriteFile(filepath.Join(media, "2024", "big.jpg"), []byte(strings.Repeat("photo", 50_000)), 0o600),
		os.WriteFile(filepath.Join(private, "secret.jpg"), []byte(secret), 0o600),
		os.Symlink("a.jpg", filepath.Join(media, "2024", "in.jpg")),
		os.Symlink("../../private/secret.jpg", filepath.Join(media, "2024", "out.jpg")),
		os.Symlink("../private", filepath.Join(media, "to-private")),
		syscall.Mkfifo(filepath.Join(media, "fifo.jpg"), 0o600),
		syscall.Mknod(filepath.Join(media, "socket.jpg"), syscall.S_IFSOCK|0o600, 0),
	)
	open, files, _ := listeners(t, base)

	for page, order := range map[string]string{"/browse/media/2024?sort=size&dir=desc": "?sort=size&dir=desc", "/search/media?q=a.jp": ""} {
		_, body := open("bob", page)
		view := "/view/media/2024/a.jpg" + order
		if !strings.Contains(body, `<a href="`+html.EscapeString(view)+`">a.jpg</a>`) {
			t.Fatalf("%s: no link to %s in %s", page, view, body)
		}
		code, body := open("bob", view)
		if code != 200 || !strings.Contains(body, `href="`+html.EscapeString("/browse/media/2024"+order)+`">media/2024</a>`) {
			t.Errorf("%s: %d, no link back to the same order in %s", view, code, body)
		}
		if rec := files(picture(body)); rec.Code != 200 || rec.Body.String() != "photo a" || rec.Header().Get("Content-Type") != "image/jpeg" {
			t.Errorf("%s: its picture gives %d %q", view, rec.Code, rec.Body)
		}
	}
	for name, want := range map[string]string{"in.jpg": "photo a", "big.jpg": strings.Repeat("photo", 50_000)} {
		_, body := open("bob", "/view/media/2024/"+name)
		if rec := files(picture(body)); rec.Code != 200 || rec.Body.String() != want {
			t.Errorf("%s: %d, %d bytes", name, rec.Code, rec.Body.Len())
		}
	}

	for _, p := range []string{
		"private/secret.jpg", "none/a.jpg", "media/2024/none.jpg", "media/2024/dir.jpg", "media/2024/out.jpg", "media/to-private/secret.jpg",
		"media/fifo.jpg", "media/socket.jpg", "media/..%2fprivate%2fsecret.jpg", "media/%2e%2e/private/secret.jpg", "media/2024/a.jpg/", "media/2024/a.jpg/x",
	} {
		if code, body := open("bob", "/view/"+p); code != 404 || strings.Contains(body, "/f/") {
			t.Errorf("bob views %s: %d", p, code)
		}
	}

	// A link outlives what was there when it was minted, but opens nothing else.
	_, body := open("bob", "/view/media/2024/a.jpg")
	link, name := picture(body), filepath.Join(media, "2024", "a.jpg")
	do(t, os.Remove(name))
	missing := files(link)
	for what, make := range map[string]func() error{
		"link out": func() error { return os.Symlink("../../private/secret.jpg", name) },
		"fifo":     func() error { return syscall.Mkfifo(name, 0o600) },
		"folder":   func() error { return os.Mkdir(name, 0o700) },
		"closed":   func() error { return os.WriteFile(name, []byte(secret), 0) },
	} {
		if what == "closed" && os.Geteuid() == 0 {
			continue // root reads everything
		}
		do(t, make())
		if rec := files(link); rec.Code != 404 || rec.Body.String() != missing.Body.String() || strings.Contains(rec.Body.String(), secret) {
			t.Errorf("%s in its place: %d %q", what, rec.Code, rec.Body)
		}
		if what == "closed" {
			if code, body := open("bob", "/view/media/2024/a.jpg"); code != 500 || strings.Contains(body, "/f/") {
				t.Errorf("the view of a file Shelf may not read: %d", code)
			}
		}
		do(t, os.Remove(name))
	}
}

// TestThumbRealFiles: a thumbnail in the cache is given only to who may open the
// file at that moment (E02-REQ-45, threats T2, I1).
func TestThumbRealFiles(t *testing.T) {
	base := t.TempDir()
	media, private := filepath.Join(base, "media"), filepath.Join(base, "private")
	photo := func(w int) []byte {
		var b bytes.Buffer
		do(t, jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, 10)), nil))
		return b.Bytes()
	}
	name := filepath.Join(media, "a.jpg")
	do(t, os.Mkdir(media, 0o700), os.Mkdir(private, 0o700),
		os.WriteFile(name, photo(100), 0o600), os.WriteFile(filepath.Join(private, "secret.jpg"), photo(200), 0o600))
	open, files, own := listeners(t, base)

	_, body := open("bob", "/browse/media")
	m := regexp.MustCompile(`src="https://shelf\.example\.ts\.net:8443(/f/[^"]+/thumb)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no thumbnail in %s", body)
	}
	want := func(what string, width int) {
		t.Helper()
		rec := files(m[1])
		if c, err := jpeg.DecodeConfig(rec.Body); rec.Code != 200 || err != nil || c.Width != width {
			t.Errorf("%s: %d, %d wide, %v; want %d", what, rec.Code, c.Width, err, width)
		}
	}
	entries := func(n int) []os.DirEntry {
		t.Helper()
		out, err := os.ReadDir(filepath.Join(own, "thumbs"))
		if err != nil || len(out) != n {
			t.Fatalf("%d entries in the cache, %v; want %d", len(out), err, n)
		}
		return out
	}
	want("made", 100)
	entry := entries(1)[0]
	want("the second time", 100)
	entries(1)
	// Another thumbnail in that entry's place shows that the cache is used.
	key, err := hex.DecodeString(entry.Name())
	do(t, err)
	other := state.NewThumbs(own, reqlog.New(io.Discard))
	other.Put([32]byte(key), photo(77))
	other.Close()
	want("from the cache", 77)
	entries(1)
	info, err := os.Stat(name)
	do(t, err, os.WriteFile(name, photo(120), 0o600), os.Chtimes(name, info.ModTime(), info.ModTime().Add(1)))
	want("the file changed in place", 120)
	entries(2)

	do(t, os.Rename(name, name+".kept"))
	missing := files(m[1])
	do(t, os.Symlink("../private/secret.jpg", name))
	for _, rec := range []*httptest.ResponseRecorder{missing, files(m[1])} {
		if rec.Code != 404 || rec.Body.String() != "404 page not found\n" {
			t.Errorf("gone, or a link that leads out: %d %q", rec.Code, rec.Body)
		}
	}
	do(t, os.Remove(name), os.Rename(name+".kept", name))
	want("back again", 120)
	if os.Geteuid() != 0 { // root reads everything
		do(t, os.Chmod(name, 0))
		if rec := files(m[1]); rec.Code != 404 {
			t.Errorf("a file Shelf may not read: %d", rec.Code)
		}
	}
	if code, body := open("bob", "/browse/private"); code != 404 || strings.Contains(body, "/f/") {
		t.Errorf("bob's page of a folder that is not his: %d", code)
	}
}
