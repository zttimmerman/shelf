package fsroot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func all(string) bool { return true }

func has(part string) func(string) bool {
	return func(name string) bool { return strings.Contains(name, part) }
}

// paths are the matches as sorted "path kind" strings.
func paths(f Found) []string {
	var out []string
	for _, m := range f.Matches {
		out = append(out, path.Join(m.Dir, m.Name)+" "+string(m.Kind))
	}
	slices.Sort(out)
	return out
}

func wantFound(t *testing.T, r *Roots, p string, match func(string) bool, want ...string) {
	t.Helper()
	f, err := r.Search(t.Context(), "media", p, 1000, match)
	if err != nil || f.Limited || f.Unreadable != 0 || f.Cause != nil {
		t.Errorf("%s: %v, %+v", p, err, f)
	}
	if got := paths(f); !slices.Equal(got, want) {
		t.Errorf("%s: found %q, want %q", p, got, want)
	}
}

func TestSearch(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, dir, "a", "b", "c-x")
	write(t, filepath.Join(dir, "a", "b", "c-x", "deep-x"), "")
	write(t, filepath.Join(dir, "x"), "")
	write(t, filepath.Join(dir, "a", "y"), "")
	mkdir(t, dir, "bad\xff")
	write(t, filepath.Join(dir, "bad\xff", `back\x`), "")
	must(t, syscall.Mkfifo(filepath.Join(dir, "fifo-x"), 0o600))
	r := open(t, dir)

	wantFound(t, r, ".", has("x"), "a/b/c-x folder", "a/b/c-x/deep-x file", "bad\xff/back\\x file", "fifo-x other", "x file")
	wantFound(t, r, "a", has("x"), "a/b/c-x folder", "a/b/c-x/deep-x file")
	wantFound(t, r, "a/b/c-x", has("x"), "a/b/c-x/deep-x file") // not itself
	wantFound(t, r, ".", has("nothing"))
}

// TestSearchLinks: a link's name can match, but nothing is found through it.
func TestSearchLinks(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	mkdir(t, parent, "sibling", marker)
	mkdir(t, dir, "sub")
	write(t, filepath.Join(dir, "sub", "file"), "")
	for name, target := range map[string]string{
		"loop": ".", "sub/up": "..", "to-dir": "sub", "to-file": "sub/file",
		"etc": "/etc", "sibling": "../sibling", "absolute-in": dir + "/sub", "dangling": "nothing", "self": "self", "sub/out": "../../sibling",
	} {
		must(t, os.Symlink(target, filepath.Join(dir, name)))
	}
	r := open(t, dir)
	wantFound(t, r, ".", all, "loop folder", "sub folder", "sub/file file", "sub/up folder", "to-dir folder", "to-file file")
	wantFound(t, r, ".", has("file"), "sub/file file", "to-file file")
	// As in a listing, the start itself may be a link inside the folder.
	wantFound(t, r, "to-dir", has("file"), "to-dir/file file")
}

func TestSearchNotFound(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	mkdir(t, parent, "sibling", marker)
	write(t, filepath.Join(dir, "file"), "")
	must(t, os.Symlink("../sibling", filepath.Join(dir, "out")))
	r := open(t, dir)
	for _, p := range append([]string{"missing", "file", "file/x", "out", "out/" + marker, "%2e%2e/sibling", "．．/sibling"}, badPaths...) {
		if f, err := r.Search(t.Context(), "media", p, 10, all); err != ErrNotFound || f.Matches != nil {
			t.Errorf("%q: %v, %v", p, f, err)
		}
	}
	for _, name := range []string{"", "Media", "sibling", "../sibling", dir} {
		if _, err := r.Search(t.Context(), name, ".", 10, all); err != ErrNotFound {
			t.Errorf("folder %q: %v", name, err)
		}
	}
	must(t, r.Close())
	if _, err := r.Search(t.Context(), "media", ".", 10, all); err == nil || err == ErrNotFound {
		t.Errorf("a closed folder: %v, want a fault", err)
	}
}

func TestSearchLimit(t *testing.T) {
	dir := t.TempDir()
	for i := range 2 * searchBatch {
		write(t, filepath.Join(mkdir(t, dir, "sub"), fmt.Sprint("deep-", i)), "")
	}
	write(t, filepath.Join(dir, "deep-no-more"), "")
	r := open(t, dir)
	const every = 2*searchBatch + 1
	for limit, limited := range map[int]bool{1: true, 5: true, searchBatch + 7: true, every: true, every + 1: false} {
		seen := 0
		f, err := r.Search(t.Context(), "media", ".", limit, func(n string) bool { seen++; return strings.HasPrefix(n, "deep") })
		if err != nil || len(f.Matches) != min(limit, every) || f.Limited != limited {
			t.Errorf("limit %d: %v, %d matches, limited %v", limit, err, len(f.Matches), f.Limited)
		}
		if seen > limit+1 { // the one other name is sub
			t.Errorf("limit %d: looked at %d names", limit, seen)
		}
		// Breadth first: the top's own match is always among them.
		if !slices.ContainsFunc(f.Matches, func(m Match) bool { return m.Dir == "." }) {
			t.Errorf("limit %d: found only what is deeper: %q", limit, paths(f))
		}
	}
}

// TestSearchCancel cancels in the middle of a directory, and between two.
func TestSearchCancel(t *testing.T) {
	dir := t.TempDir()
	for i := range 3 * searchBatch {
		write(t, filepath.Join(dir, fmt.Sprint("file-", i)), "")
	}
	for i := range 50 {
		mkdir(t, dir, "sub", fmt.Sprint(i), "x")
	}
	r := open(t, dir)
	for p, at := range map[string]int{".": 10, "sub": 55} {
		ctx, cancel := context.WithCancel(t.Context())
		seen := 0
		f, err := r.Search(ctx, "media", p, 10_000, func(string) bool {
			if seen++; seen == at {
				cancel()
			}
			return true
		})
		if err != context.Canceled || len(f.Matches) != seen || seen < at || seen >= at+searchBatch {
			t.Errorf("%s: %v, %d matches after %d names, canceled at %d", p, err, len(f.Matches), seen, at)
		}
		if p == "sub" && seen != at { // each directory holds one entry
			t.Errorf("read %d more directories after the cancel", seen-at)
		}
	}
}

// TestSearchDeadline runs on a fake clock: each directory takes 1 s.
func TestSearchDeadline(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, dir, strings.Repeat("d/", 30))
	r := open(t, dir)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 9500*time.Millisecond)
		defer cancel()
		f, err := r.Search(ctx, "media", ".", 1000, func(string) bool { time.Sleep(time.Second); return true })
		if err != context.DeadlineExceeded || len(f.Matches) != 10 || f.Limited || f.Unreadable != 0 {
			t.Errorf("%v, %+v; want 10 matches", err, f)
		}
	})
}

func TestSearchUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	mkdir(t, dir, "closed-1", "x")
	mkdir(t, dir, "closed-2", "x")
	mkdir(t, dir, "fine", "x")
	mkdir(t, dir, "names-only", "x", "x")
	chmod := func(name string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(dir, name)
		must(t, os.Chmod(p, mode))
		t.Cleanup(func() { _ = os.Chmod(p, 0o700) }) // #nosec G302 -- a directory, so the test can clean up
	}
	chmod("closed-1", 0)
	chmod("closed-2", 0)
	chmod("names-only", 0o400)
	r := open(t, dir)

	f, err := r.Search(t.Context(), "media", ".", 1000, has("x"))
	if got := paths(f); err != nil || !slices.Equal(got, []string{"fine/x folder", "names-only/x folder"}) {
		t.Errorf("%v, found %q", err, got)
	}
	if f.Unreadable != 3 || !errors.Is(f.Cause, syscall.EACCES) || strings.Contains(f.Cause.Error(), "closed") || strings.Contains(f.Cause.Error(), "names-only") {
		t.Errorf("%d unreadable, cause %v; want 3 and a permission fault with no path", f.Unreadable, f.Cause)
	}
	if f, err := r.Search(t.Context(), "media", "closed-1", 1000, all); !errors.Is(err, syscall.EACCES) || strings.Contains(err.Error(), "closed") || f.Unreadable != 0 {
		t.Errorf("an unreadable start: %v, %+v", err, f)
	}
}

// TestSearchVanished: a directory that goes away during the walk, or that a
// link out of the folder replaces, is no fault.
func TestSearchVanished(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	mkdir(t, parent, "sibling", marker)
	mkdir(t, dir, "gone", "x")
	mkdir(t, dir, "swapped", "x")
	write(t, filepath.Join(dir, "sub"), "") // read with the two above
	r := open(t, dir)
	var once sync.Once
	wantFound(t, r, ".", func(string) bool {
		once.Do(func() {
			must(t, os.RemoveAll(filepath.Join(dir, "gone")))
			must(t, os.RemoveAll(filepath.Join(dir, "swapped")))
			must(t, os.Symlink("../sibling", filepath.Join(dir, "swapped")))
		})
		return true
	}, "gone folder", "sub file", "swapped folder")
}

// TestSearchRace swaps a directory for a link out of the folder while it is
// searched (threat T2).
func TestSearchRace(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	real, evil, swap := mkdir(t, dir, "real"), filepath.Join(dir, "evil"), filepath.Join(dir, "swap")
	mkdir(t, real, "inside")
	mkdir(t, parent, "sibling", marker)
	mkdir(t, parent, "sibling", "inside", marker)
	must(t, os.Symlink("../sibling", evil))
	r := open(t, dir)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Rename(real, swap)
			_ = os.Rename(swap, real)
			_ = os.Rename(evil, swap)
			_ = os.Rename(swap, evil)
		}
	})
	swapped := 0
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		f, err := r.Search(t.Context(), "media", ".", 1000, all)
		if err != nil || f.Unreadable != 0 {
			t.Errorf("%v, %+v", err, f)
			break
		}
		for _, m := range f.Matches {
			if m.Name == marker {
				t.Errorf("found %+v from outside the folder", m)
			}
			if m.Dir == "swap" {
				swapped++
			}
		}
	}
	close(stop)
	wg.Wait()
	if swapped == 0 {
		t.Error("the directory was never read under the swapped name, so this checks nothing")
	}
}
