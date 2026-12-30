package fsroot

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func readAll(t *testing.T, r *Roots, p string) (string, error) {
	t.Helper()
	f, err := r.Open("media", p)
	if err != nil {
		if f != nil {
			t.Errorf("%.40q: contents and an error", p)
		}
		return "", err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("%.40q: %v", p, err)
	}
	if f.ModTime.IsZero() {
		t.Errorf("%.40q: no time", p)
	}
	if int64(len(b)) != f.Size {
		t.Errorf("%.40q: %d bytes, but size %d", p, len(b), f.Size)
	}
	return string(b), nil
}

// TestOpenFile: only a regular file inside the folder opens, and nothing else
// makes Open wait (E02-REQ-17, threats T1, T2).
func TestOpenFile(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	outside := mkdir(t, parent, "sibling")
	write(t, filepath.Join(outside, marker), marker)
	mkdir(t, dir, "sub")
	write(t, filepath.Join(dir, "sub", "file"), "hello")
	write(t, filepath.Join(dir, "empty"), "")
	must(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600))
	must(t, syscall.Mknod(filepath.Join(dir, "socket"), syscall.S_IFSOCK|0o600, 0))
	for name, target := range map[string]string{
		"to-file": "sub/file", "to-sub": "sub",
		"to-fifo": "fifo", "to-socket": "socket", "loop": "loop", "dangling": "nothing",
		"out": "../sibling/" + marker, "out-dir": "../sibling", "passwd": "/etc/passwd", "absolute-in": filepath.Join(dir, "sub", "file"),
	} {
		must(t, os.Symlink(target, filepath.Join(dir, name)))
	}
	r := open(t, dir)

	for p, want := range map[string]string{"sub/file": "hello", "to-file": "hello", "to-sub/file": "hello", "empty": ""} {
		if got, err := readAll(t, r, p); err != nil || got != want {
			t.Errorf("%s: %q, %v", p, got, err)
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, p := range append([]string{
			".", "sub", "to-sub", "missing", "sub/file/x", "fifo", "to-fifo", "fifo/x", "socket", "to-socket", "loop", "dangling",
			"out", "out-dir", "out-dir/" + marker, "passwd", "absolute-in", "%2e%2e/sibling/" + marker, "．．/sibling/" + marker,
			strings.Repeat("a", 5000),
		}, badPaths...) {
			if f, err := r.Open("media", p); err != ErrNotFound || f != nil {
				t.Errorf("%.40q: %v, want ErrNotFound", p, err)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Open waits, perhaps for a writer to the FIFO")
	}
	for _, name := range []string{"", "Media", "sibling", "../sibling"} {
		if _, err := r.Open(name, "sub/file"); err != ErrNotFound {
			t.Errorf("folder %q: %v", name, err)
		}
	}
}

// TestSeek: contents are read from where Seek says, also past the end, as for a
// byte range (E02-REQ-25).
func TestSeek(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "file"), "0123456789")
	f, err := open(t, dir).Open("media", "file")
	must(t, err)
	defer func() { _ = f.Close() }()
	for _, c := range []struct {
		offset int64
		want   string
	}{{7, "789"}, {0, "0123456789"}, {9, "9"}, {10, ""}, {1 << 40, ""}} {
		at, err := f.Seek(c.offset, io.SeekStart)
		must(t, err)
		if got, err := io.ReadAll(f); err != nil || at != c.offset || string(got) != c.want {
			t.Errorf("from %d: at %d, %q, %v", c.offset, at, got, err)
		}
	}
}

// TestOpenLeavesWriter: a process that waits to write to a FIFO still waits
// after Open. Opening the FIFO would let it go on, and then break its pipe.
func TestOpenLeavesWriter(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	must(t, syscall.Mkfifo(fifo, 0o600))
	r := open(t, dir)
	root, err := os.OpenRoot(dir)
	must(t, err)
	defer func() { _ = root.Close() }()
	released := make(chan error, 1)
	go func() {
		w, err := root.OpenFile("fifo", os.O_WRONLY, 0) // waits for a reader
		if err == nil {
			err = w.Close()
		}
		released <- err
	}()
	// Long enough for the writer to be waiting during most of it.
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if _, err := r.Open("media", "fifo"); err != ErrNotFound {
			t.Fatalf("a FIFO: %v", err)
		}
	}
	select {
	case err := <-released:
		t.Fatalf("Open let the writer go on: %v", err)
	default:
	}
	reader, err := root.OpenFile("fifo", os.O_RDONLY, 0) // now it may, which shows that it was waiting
	must(t, err)
	defer func() { _ = reader.Close() }()
	must(t, <-released)
}

// TestOpenUnreadableOthers: what is not a file is not found, also if Shelf may
// not open it (E02-REQ-02).
func TestOpenUnreadableOthers(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	must(t, os.Mkdir(filepath.Join(dir, "closed"), 0))
	must(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0))
	r := open(t, dir)
	for _, p := range []string{"closed", "fifo"} {
		if _, err := r.Open("media", p); err != ErrNotFound {
			t.Errorf("%s: %v, want ErrNotFound", p, err)
		}
	}
}

// TestOpenFileFaults: a fault is not ErrNotFound, and names no path (INV-14).
func TestOpenFileFaults(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, marker), "x")
	r := open(t, dir)

	f, err := r.Open("media", marker)
	must(t, err)
	if _, err := f.Seek(-1, io.SeekStart); err == nil || strings.Contains(err.Error(), marker) {
		t.Errorf("seeking before the start: %v", err)
	}
	must(t, f.Close())
	if _, err := f.Seek(0, io.SeekStart); err == nil || strings.Contains(err.Error(), marker) {
		t.Errorf("seeking in a closed file: %v", err)
	}
	_, err = f.Read(make([]byte, 1))
	if err == nil || err == io.EOF || strings.Contains(err.Error(), marker) {
		t.Errorf("reading a closed file: %v", err)
	}
	if err := f.Close(); err == nil || strings.Contains(err.Error(), marker) {
		t.Errorf("closing a closed file: %v", err)
	}

	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	must(t, os.Chmod(filepath.Join(dir, marker), 0))
	_, err = r.Open("media", marker)
	if pe, ok := err.(*fs.PathError); err == nil || err == ErrNotFound || ok || strings.Contains(err.Error(), marker) || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("a file Shelf may not read: %v %v", err, pe)
	}
}

// TestOpenFileRace swaps a file for a link that leads out, and back, while it
// is opened. Whatever opens is the file inside.
func TestOpenFileRace(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	outside := mkdir(t, parent, "sibling")
	write(t, filepath.Join(outside, "file"), marker)
	name, next := filepath.Join(dir, "file"), filepath.Join(parent, "next")
	write(t, name, "in")
	r := open(t, dir)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			var err error
			switch i % 3 {
			case 0:
				err = os.Symlink("../sibling/file", next)
			case 1:
				err = os.WriteFile(next, []byte("in"), 0o600)
			case 2:
				err = syscall.Mkfifo(next, 0o600)
			}
			// The rename swaps it in one step.
			if err != nil || os.Rename(next, name) != nil {
				t.Errorf("cannot swap the file: %v", err)
				return
			}
		}
	})
	opened, refused := 0, 0
	for end := time.Now().Add(time.Second); time.Now().Before(end) && !t.Failed(); {
		switch got, err := readAll(t, r, "file"); {
		case err == ErrNotFound:
			refused++
		case err != nil:
			t.Errorf("open: %v", err)
		case got != "in":
			t.Errorf("read %q from outside the folder", got)
		default:
			opened++
		}
	}
	close(stop)
	wg.Wait()
	if !t.Failed() && (opened == 0 || refused == 0) {
		t.Errorf("opened %d times and refused %d times, so this checks nothing", opened, refused)
	}
}
