package state_test

import (
	"bytes"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/state"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func key(n byte) [32]byte { return [32]byte{0: 0xab, 31: n} }

func keyName(n byte) string { k := key(n); return hex.EncodeToString(k[:]) }

// thumbsIn returns a cache on a state directory, and its log.
func thumbsIn(t *testing.T, dir string) (*state.Thumbs, *syncBuffer) {
	t.Helper()
	log := &syncBuffer{}
	c := state.NewThumbs(dir, reqlog.New(log))
	t.Cleanup(c.Close)
	return c, log
}

// files returns the names in the cache's folder, and what they take on a disk
// with blocks of 4 kB.
func files(t *testing.T, dir string) ([]string, int64) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "thumbs"))
	must(t, err)
	var names []string
	total := int64(0)
	for _, e := range entries {
		info, err := e.Info()
		must(t, err)
		names = append(names, e.Name())
		total += max(4096, (info.Size()+4095)/4096*4096)
	}
	return names, total
}

func wantEntry(t *testing.T, c *state.Thumbs, n byte, want []byte, known bool) {
	t.Helper()
	got, ok := c.Get(key(n))
	if ok != known || !bytes.Equal(got, want) || (got == nil) != (want == nil) {
		t.Errorf("entry %d: %q, %v; want %q, %v", n, got, ok, want, known)
	}
}

func TestThumbs(t *testing.T) {
	dir := t.TempDir()
	c, log := thumbsIn(t, dir)
	wantEntry(t, c, 1, nil, false)
	if _, err := os.Stat(filepath.Join(dir, "thumbs")); err == nil {
		t.Error("a read made the folder")
	}
	c.Put(key(1), []byte("a thumbnail"))
	c.Put(key(2), nil)
	c.Put(key(1), []byte("another"))
	again, _ := thumbsIn(t, dir) // as after a restart
	for _, c := range []*state.Thumbs{c, again} {
		wantEntry(t, c, 1, []byte("another"), true)
		wantEntry(t, c, 2, nil, true)
		wantEntry(t, c, 3, nil, false)
	}
	if names, _ := files(t, dir); !slices.Equal(names, []string{keyName(1), keyName(2)}) {
		t.Errorf("files %q", names)
	}
	for name, want := range map[string]fs.FileMode{"thumbs": 0o700 | fs.ModeDir, "thumbs/" + keyName(1): 0o600} {
		info, err := os.Stat(filepath.Join(dir, name))
		must(t, err)
		if info.Mode() != want {
			t.Errorf("%s has mode %v, want %v", name, info.Mode(), want)
		}
	}
	if log.b.Len() != 0 {
		t.Errorf("log: %s", &log.b)
	}
}

// TestThumbsTorn: a damaged entry counts as absent, never as a failure, and can
// be made again (E02-REQ-42).
func TestThumbsTorn(t *testing.T) {
	dir := t.TempDir()
	c, _ := thumbsIn(t, dir)
	c.Put(key(1), []byte("a thumbnail"))
	c.Put(key(2), nil)
	for n, want := range map[byte][]byte{1: []byte("a thumbnail"), 2: nil} {
		path := filepath.Join(dir, "thumbs", keyName(n))
		good, err := os.ReadFile(path) // #nosec G304 -- the test's own file
		must(t, err)
		bad := [][]byte{make([]byte, len(good)), append(bytes.Clone(good), 0), bytes.Repeat([]byte{1}, 5_000_000)}
		for i := range good {
			flipped := bytes.Clone(good)
			flipped[i] ^= 1
			bad = append(bad, flipped, good[:i])
		}
		for _, b := range bad {
			must(t, os.WriteFile(path, b, 0o600)) // #nosec G703 -- the test's own file
			wantEntry(t, c, n, nil, false)
		}
		c.Put(key(n), want)
		wantEntry(t, c, n, want, true)
	}
}

// TestThumbsCap: the oldest entries go first, failures count too, and the total
// stays under the cap, also after a restart (E02-REQ-43).
func TestThumbsCap(t *testing.T) {
	const limit = 10*4096 + 100
	dir := t.TempDir()
	c, _ := thumbsIn(t, dir)
	c.SetLimit(limit)
	check := func(c *state.Thumbs, first, last byte) {
		t.Helper()
		names, total := files(t, dir)
		if total > limit {
			t.Errorf("%d bytes, over the limit", total)
		}
		var want []string
		for n := first; n <= last; n++ {
			want = append(want, keyName(n))
			if _, ok := c.Get(key(n)); !ok {
				t.Errorf("entry %d is gone", n)
			}
		}
		if !slices.Equal(names, want) {
			t.Errorf("files %q, want %d to %d", names, first, last)
		}
	}
	big := bytes.Repeat([]byte{7}, 5000) // two blocks
	for n := range byte(8) {
		c.Put(key(n), big)
	}
	check(c, 3, 7)
	c.Put(key(7), big) // the same again takes no more room, but may cost an old one
	c.Put(key(8), big)
	check(c, 4, 8)
	for n := byte(9); n < 30; n++ {
		c.Put(key(n), nil)
	}
	check(c, 20, 29)

	// After a restart the order is that of the files' times.
	begin := time.Now().Add(-time.Hour)
	for n := byte(20); n < 30; n++ {
		at := begin.Add(time.Duration(n) * time.Second)
		must(t, os.Chtimes(filepath.Join(dir, "thumbs", keyName(n)), at, at))
	}
	oldest := begin.Add(time.Second)
	must(t, os.Chtimes(filepath.Join(dir, "thumbs", keyName(25)), oldest, oldest))
	// What an interrupted write left goes; what is not Shelf's stays.
	must(t, os.WriteFile(filepath.Join(dir, "thumbs", keyName(40)+".tmp"), big, 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "thumbs", "notes.tmp"), nil, 0o600))
	must(t, os.Mkdir(filepath.Join(dir, "thumbs", keyName(41)), 0o700))
	c, _ = thumbsIn(t, dir)
	c.SetLimit(limit)
	c.Put(key(30), big)
	names, _ := files(t, dir)
	want := []string{keyName(41), "notes.tmp"}
	for _, n := range []byte{21, 22, 23, 24, 26, 27, 28, 29, 30} {
		want = append(want, keyName(n))
	}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("after a restart: %q, want %q", names, want)
	}
}

// TestThumbsNoFolder: without a state directory nothing is kept, and the log
// says so once, with no path (E02-REQ-44). Later writes find the folder again.
func TestThumbsNoFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "secret-dir")
	c, log := thumbsIn(t, dir)
	for n := range byte(3) {
		c.Put(key(n), []byte("x"))
		wantEntry(t, c, n, nil, false)
	}
	if got := log.b.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, `"level":"WARN","msg":"thumbnail cache cannot be written, thumbnails are made each time","error":"no such file or directory"`) || strings.Contains(got, "secret") {
		t.Errorf("log: %s", got)
	}
	must(t, os.Mkdir(dir, 0o700))
	c.Put(key(1), []byte("x"))
	wantEntry(t, c, 1, []byte("x"), true)
	if got := log.b.String(); strings.Count(got, "\n") != 2 || !strings.Contains(got, `"msg":"thumbnail cache can be written again"`) {
		t.Errorf("log: %s", got)
	}

	// Someone deletes the folder while Shelf runs.
	must(t, os.RemoveAll(filepath.Join(dir, "thumbs")))
	wantEntry(t, c, 1, nil, false)
	c.Put(key(2), []byte("y"))
	wantEntry(t, c, 2, []byte("y"), true)
	if got := log.b.String(); strings.Count(got, "\n") != 2 {
		t.Errorf("log: %s", got)
	}
}

// TestThumbsHalfWritten: when an entry is written but cannot take its name, its
// temporary file goes (E02-REQ-44).
func TestThumbsHalfWritten(t *testing.T) {
	dir := t.TempDir()
	c, log := thumbsIn(t, dir)
	must(t, os.MkdirAll(filepath.Join(dir, "thumbs", keyName(1)), 0o700))
	c.Put(key(1), []byte("x"))
	wantEntry(t, c, 1, nil, false)
	if names, _ := files(t, dir); !slices.Equal(names, []string{keyName(1)}) {
		t.Errorf("files %q", names)
	}
	if got := log.b.String(); strings.Count(got, "\n") != 1 || strings.Contains(got, keyName(1)) {
		t.Errorf("log: %s", got)
	}
}

// TestThumbsFailedWrite: when the temporary file cannot be written, what is
// there under its name goes, as a part of an entry would on a full disk. The old
// entries stay (E02-REQ-44).
func TestThumbsFailedWrite(t *testing.T) {
	dir := t.TempDir()
	c, log := thumbsIn(t, dir)
	c.Put(key(1), []byte("x"))
	must(t, os.Mkdir(filepath.Join(dir, "thumbs", keyName(2)+".tmp"), 0o700))
	c.Put(key(2), []byte("y"))
	wantEntry(t, c, 1, []byte("x"), true)
	wantEntry(t, c, 2, nil, false)
	if names, _ := files(t, dir); !slices.Equal(names, []string{keyName(1)}) {
		t.Errorf("files %q", names)
	}
	if got := log.b.String(); strings.Count(got, "\n") != 1 || strings.Contains(got, keyName(2)) {
		t.Errorf("log: %s", got)
	}
}

// TestThumbsReadOnly: in a folder that Shelf cannot write, a write makes no file
// at all, two of them give one log line, and the old entries stay (E02-REQ-44).
func TestThumbsReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everywhere")
	}
	dir := t.TempDir()
	c, log := thumbsIn(t, dir)
	c.Put(key(1), []byte("x"))
	folder := filepath.Join(dir, "thumbs")
	must(t, os.Chmod(folder, 0o500))                    // #nosec G302 -- a folder needs x
	defer func() { must(t, os.Chmod(folder, 0o700)) }() // #nosec G302 -- a folder needs x
	c.Put(key(2), []byte("y"))
	c.Put(key(3), []byte("y"))
	wantEntry(t, c, 1, []byte("x"), true)
	wantEntry(t, c, 2, nil, false)
	if names, _ := files(t, dir); len(names) != 1 {
		t.Errorf("files %q", names)
	}
	if got := log.b.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, `"error":"permission denied"`) || strings.Contains(got, keyName(2)) {
		t.Errorf("log: %s", got)
	}
}
