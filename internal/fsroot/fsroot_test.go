package fsroot

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// marker is in the name of every file that no listing may show.
const marker = "outside-the-folder"

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func mkdir(t testing.TB, elem ...string) string {
	t.Helper()
	p := filepath.Join(elem...)
	must(t, os.MkdirAll(p, 0o700)) // #nosec G703 -- a test's own directory
	return p
}

func write(t testing.TB, p, content string) {
	t.Helper()
	must(t, os.WriteFile(p, []byte(content), 0o600)) // #nosec G703 -- a test's own directory
}

// open opens dir as the folder "media", with a config directory elsewhere.
func open(t testing.TB, dir string) *Roots {
	t.Helper()
	config := t.TempDir()
	r, problems := Open(filepath.Join(config, "shelf.toml"), filepath.Join(config, "state"), []Folder{{Name: "media", Path: dir}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// byName returns the listing as a map.
func byName(t *testing.T, r *Roots, p string) map[string]Entry {
	t.Helper()
	list, err := r.List("media", p)
	if err != nil {
		t.Fatalf("%q: %v", p, err)
	}
	out := map[string]Entry{}
	for _, e := range list {
		out[e.Name] = e
	}
	if len(out) != len(list) {
		t.Errorf("%q: a name is listed twice", p)
	}
	return out
}

func TestList(t *testing.T) {
	dir := t.TempDir()
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	mkdir(t, dir, "sub", "deeper")
	write(t, filepath.Join(dir, "sub", "inner"), "x")
	write(t, filepath.Join(dir, "a.txt"), "hello")
	must(t, os.Chtimes(filepath.Join(dir, "a.txt"), old, old))
	must(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600))
	for _, n := range []string{"bad\xffname", `back\slash`, "．．", "%2e%2e", "new\nline"} {
		write(t, filepath.Join(dir, n), "")
	}

	r := open(t, dir)
	got := byName(t, r, ".")
	if e := got["a.txt"]; e.Kind != File || e.Size != 5 || !e.ModTime.Equal(old) {
		t.Errorf("a.txt: %+v", e)
	}
	if e := got["sub"]; e.Kind != Dir || e.Size != 0 || e.ModTime.IsZero() {
		t.Errorf("sub: %+v", e)
	}
	if e := got["fifo"]; e.Kind != Other || e.Size != 0 || e.ModTime.IsZero() {
		t.Errorf("fifo: %+v", e)
	}
	if len(got) != 8 {
		t.Errorf("%d entries, want 8: %v", len(got), got)
	}
	if got := byName(t, r, "sub"); len(got) != 2 || got["deeper"].Kind != Dir || got["inner"].Size != 1 {
		t.Errorf("sub: %v", got)
	}
	if got := byName(t, r, "sub/deeper"); len(got) != 0 {
		t.Errorf("empty directory: %v", got)
	}
}

func TestListNotFound(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	mkdir(t, parent, "sibling", marker)
	write(t, filepath.Join(dir, "file"), "x")
	must(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600))
	must(t, os.Symlink("loop", filepath.Join(dir, "loop")))
	r := open(t, dir)

	paths := append([]string{
		"missing", "missing/x", "file", "file/x", "fifo", "fifo/x", "loop", "loop/x",
		strings.Repeat("a", 5000), strings.Repeat("a/", 5000) + "a",
		"%2e%2e", "%2e%2e/sibling", "%252e%252e", "．．", "．．/sibling", "‥", "․․/sibling", "..;", "... ", "etc/passwd",
	}, badPaths...)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, p := range paths {
			if list, err := r.List("media", p); err != ErrNotFound || list != nil {
				t.Errorf("%.40q: %v, %v", p, list, err)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("a listing hangs, perhaps on the FIFO")
	}
	for _, name := range []string{"", "Media", "sibling", "../sibling", dir} {
		if _, err := r.List(name, "."); err != ErrNotFound {
			t.Errorf("folder %q: %v", name, err)
		}
	}
}

// TestLookAlikeNames: a directory may really have such a name.
func TestLookAlikeNames(t *testing.T) {
	dir := t.TempDir()
	r := open(t, dir)
	for _, n := range []string{"%2e%2e", "%252e%252e", "．．", "‥", "..."} {
		mkdir(t, dir, n, "in "+n)
		if got := byName(t, r, n); len(got) != 1 || got["in "+n].Kind != Dir {
			t.Errorf("%q: %v", n, got)
		}
	}
}

func TestLinks(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	outside := mkdir(t, parent, "sibling")
	write(t, filepath.Join(outside, marker), "secret")
	mkdir(t, dir, "sub", "deeper")
	write(t, filepath.Join(dir, "file"), "hello")

	in := map[string]string{ // name to target
		"sub/up-to-file": "../file",
		"sub/up-to-dir":  "../sub/deeper",
		"sub/top":        "..",
		"to-file":        "file",
		"to-dir":         "sub",
		"chain":          "to-dir",
	}
	out := map[string]string{
		"etc":            "/etc",
		"passwd":         "/etc/passwd",
		"sibling":        "../sibling",
		"sibling-file":   "../sibling/" + marker,
		"absolute-in":    dir + "/sub", // os.Root refuses every absolute link
		"out-and-back":   "../media/sub",
		"dangling":       "nothing",
		"self":           "self",
		"through":        "sibling",
		"sub/escape":     "../../sibling",
		"sub/deeper/etc": "../../etc",
		"parent":         "..",
	}
	for _, links := range []map[string]string{in, out} {
		for name, target := range links {
			must(t, os.Symlink(target, filepath.Join(dir, name)))
		}
	}
	r := open(t, dir)

	for name, want := range map[string]Kind{"sub/up-to-file": File, "sub/up-to-dir": Dir, "sub/top": Dir, "to-file": File, "to-dir": Dir, "chain": Dir} {
		e := byName(t, r, filepath.Dir(name))[filepath.Base(name)]
		if e.Kind != want || e.ModTime.IsZero() || (want == File) != (e.Size == 5) {
			t.Errorf("%s: %+v, want its target's kind, size and time", name, e)
		}
		if _, err := r.List("media", name); (err == nil) != (want == Dir) {
			t.Errorf("opening %s: %v", name, err)
		}
	}
	for name := range out {
		e := byName(t, r, filepath.Dir(name))[filepath.Base(name)]
		if e != (Entry{Name: filepath.Base(name), Kind: Link}) {
			t.Errorf("%s: %+v, want a plain link and nothing about its target", name, e)
		}
		for _, p := range []string{name, name + "/x", name + "/" + marker} {
			if _, err := r.List("media", p); err != ErrNotFound {
				t.Errorf("opening %s: %v", p, err)
			}
		}
	}
}

func TestUnreadableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	closed := mkdir(t, dir, "closed-name", "x")
	for mode, p := range map[os.FileMode]string{
		0o000: "closed-name",   // cannot be opened
		0o400: "closed-name",   // its entries cannot be read
		0o600: "closed-name/x", // cannot be passed through
	} {
		must(t, os.Chmod(filepath.Dir(closed), mode))
		_, err := open(t, dir).List("media", p)
		must(t, os.Chmod(filepath.Dir(closed), 0o700)) // #nosec G302 -- a directory, so the test can clean up
		if !errors.Is(err, syscall.EACCES) {
			t.Errorf("mode %o: %v, want a permission fault", mode, err)
		} else if strings.Contains(err.Error(), "closed-name") || strings.Contains(err.Error(), dir) {
			t.Errorf("mode %o: the error holds the path: %v", mode, err)
		}
	}
}

func TestListAfterClose(t *testing.T) {
	r := open(t, t.TempDir())
	must(t, r.Close())
	if _, err := r.List("media", "."); err == nil || err == ErrNotFound {
		t.Errorf("a closed folder: %v, want a fault", err)
	}
}

// TestRace swaps a directory for a link out of the folder while it is listed
// (threat T2).
func TestRace(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	mkdir(t, parent, "sibling", "deeper")
	// The outside has the same names, but bigger, so a stat of the wrong one shows.
	inside, outside := mkdir(t, dir, "real"), filepath.Join(parent, "sibling")
	for _, d := range []string{inside, outside} {
		for i := range 20 {
			content := "in"
			if d == outside {
				content = marker
			}
			write(t, filepath.Join(d, strings.Repeat("f", i+1)), content)
		}
	}
	write(t, filepath.Join(outside, marker), "")
	must(t, os.Symlink("../sibling", filepath.Join(dir, "evil")))
	mkdir(t, inside, "deeper")
	write(t, filepath.Join(outside, "deeper", marker), "")
	swap := filepath.Join(dir, "swap")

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
			// The directory, then the link, then nothing, under one name.
			_ = os.Rename(inside, swap)
			_ = os.Rename(swap, inside)
			_ = os.Rename(filepath.Join(dir, "evil"), swap)
			_ = os.Rename(swap, filepath.Join(dir, "evil"))
		}
	})
	listed := 0
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		for _, p := range []string{"swap", "swap/deeper", "."} {
			list, err := r.List("media", p)
			if err != nil {
				if err != ErrNotFound {
					t.Errorf("%s: %v", p, err)
				}
				continue
			}
			if p == "swap" {
				listed++
			}
			for _, e := range list {
				if e.Name == marker || e.Size > int64(len("in")) {
					t.Fatalf("%s: listed %+v from outside the folder", p, e)
				}
			}
		}
	}
	close(stop)
	wg.Wait()
	if listed == 0 {
		t.Error("the directory was never listed under the swapped name, so this checks nothing")
	}
}

// TestLinkRace retargets links between the inside and the outside of the folder
// while their directory is listed (threat T2).
func TestLinkRace(t *testing.T) {
	parent := t.TempDir()
	dir := mkdir(t, parent, "media")
	outside := mkdir(t, parent, "sibling")
	write(t, filepath.Join(dir, "in"), "in")
	write(t, filepath.Join(outside, "big"), strings.Repeat(marker, 10))
	r := open(t, dir)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for link, out := range map[string]string{"to-file": "../sibling/big", "to-dir": "../sibling"} {
		must(t, os.Symlink("in", filepath.Join(dir, link)))
		wg.Go(func() {
			next := filepath.Join(parent, link)
			for {
				for _, target := range []string{out, "in"} {
					select {
					case <-stop:
						return
					default:
					}
					// The rename swaps the target in one step.
					if os.Symlink(target, next) != nil || os.Rename(next, filepath.Join(dir, link)) != nil {
						t.Errorf("cannot retarget %s", link)
						return
					}
				}
			}
		})
	}
	seen := map[Kind]bool{}
	for end := time.Now().Add(time.Second); time.Now().Before(end) && !t.Failed(); {
		list, err := r.List("media", ".")
		if err != nil {
			t.Errorf("listing: %v", err)
		}
		for _, e := range list {
			if e.Kind == Dir || e.Size > int64(len("in")) {
				t.Errorf("%+v has details from outside the folder", e)
			}
			if e.Name != "in" {
				seen[e.Kind] = true
			}
		}
	}
	close(stop)
	wg.Wait()
	if !t.Failed() && (!seen[File] || !seen[Link]) {
		t.Errorf("the links were seen only as %v, so this checks nothing", seen)
	}
}

func TestOpenProblems(t *testing.T) {
	base := t.TempDir()
	config := mkdir(t, base, "config")
	state := mkdir(t, config, "state")
	mkdir(t, state, "audit")
	good := mkdir(t, base, "good")
	mkdir(t, base, "config-not") // only the name is alike
	file := filepath.Join(base, "file")
	write(t, file, "")
	fifo := filepath.Join(base, "fifo")
	must(t, syscall.Mkfifo(fifo, 0o600))
	link := func(name, target string) string {
		p := filepath.Join(base, name)
		must(t, os.Symlink(target, p))
		return p
	}

	for name, c := range map[string]struct{ path, want string }{
		"good":              {good, ""},
		"alike":             {filepath.Join(base, "config-not"), ""},
		"link to good":      {link("l0", good), ""},
		"missing":           {filepath.Join(base, "missing"), "cannot open"},
		"file":              {file, "cannot open"},
		"fifo":              {fifo, "cannot open"},
		"config":            {config, "must not contain"},
		"link to config":    {link("l1", config), "must not contain"},
		"link to state":     {link("l2", state), "must not contain"},
		"link below state":  {link("l3", filepath.Join(state, "audit")), "must not contain"},
		"link above config": {link("l4", base), "must not contain"},
		"link to /":         {link("l5", "/"), "must not contain"},
		"relative link":     {link("l6", "config/../config"), "must not contain"},
	} {
		t.Run(name, func(t *testing.T) {
			r, problems := Open(filepath.Join(config, "shelf.toml"), state, []Folder{{Name: "ok", Path: good}, {Name: "x", Path: c.path}})
			if c.want == "" {
				if len(problems) > 0 {
					t.Fatal(problems)
				}
				must(t, r.Close())
				return
			}
			if r != nil || len(problems) != 1 || problems[0].Folder != 1 || !strings.Contains(problems[0].Message, c.want) {
				t.Fatalf("%v, want one problem about folder 1 with %q", problems, c.want)
			}
			if strings.Contains(problems[0].Message, base) {
				t.Errorf("the message holds a path: %s", problems[0].Message)
			}
		})
	}
}

// TestOpenStateElsewhere: the state directory can be a mount or a link.
func TestOpenStateElsewhere(t *testing.T) {
	base := t.TempDir()
	config, disk := mkdir(t, base, "config"), mkdir(t, base, "disk")
	mkdir(t, disk, "state")
	state := filepath.Join(config, "state")
	must(t, os.Symlink("../disk/state", state))
	if r, problems := Open(filepath.Join(config, "shelf.toml"), state, []Folder{{Name: "x", Path: disk}}); r != nil || len(problems) != 1 {
		t.Errorf("a folder that holds the state directory: %v", problems)
	}
}

// TestOpenLinkedConfigFile: the directory that really holds the config file is
// private too.
func TestOpenLinkedConfigFile(t *testing.T) {
	base := t.TempDir()
	config, disk, good := mkdir(t, base, "config"), mkdir(t, base, "disk"), mkdir(t, base, "good")
	below := mkdir(t, disk, "real", "below")
	write(t, filepath.Join(disk, "real", "shelf.toml"), "")
	must(t, os.Symlink("../disk/real/shelf.toml", filepath.Join(config, "second")))
	must(t, os.Symlink("second", filepath.Join(config, "shelf.toml")))
	for dir, ok := range map[string]bool{good: true, disk: false, filepath.Join(disk, "real"): false, below: false, config: false} {
		r, problems := Open(filepath.Join(config, "shelf.toml"), filepath.Join(config, "state"), []Folder{{Name: "x", Path: dir}})
		if (len(problems) == 0) != ok || (r != nil) != ok {
			t.Errorf("%s: %v, want accepted: %v", dir, problems, ok)
		}
		if r != nil {
			_ = r.Close()
		}
	}
}

func TestOpenStateDirFault(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens everything")
	}
	config := t.TempDir()
	locked := mkdir(t, config, "locked")
	must(t, os.Chmod(locked, 0))
	defer func() { _ = os.Chmod(locked, 0o700) }() // #nosec G302 -- a directory, so the test can clean up
	r, problems := Open(filepath.Join(config, "shelf.toml"), filepath.Join(locked, "state"), nil)
	if r != nil || len(problems) != 1 || problems[0].Folder != -1 || problems[0].Message != "cannot open the state directory: permission denied" {
		t.Errorf("%v, want one problem naming the state directory", problems)
	}
}

func TestOpenWithoutConfigDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	r, problems := Open(filepath.Join(missing, "shelf.toml"), filepath.Join(missing, "state"), []Folder{{Name: "x", Path: t.TempDir()}})
	if r != nil || len(problems) != 1 || problems[0].Folder != -1 || strings.Contains(problems[0].Message, missing) {
		t.Errorf("%v", problems)
	}
}

// FuzzList lists random paths, in a folder that also holds a random link. What
// it opens must be inside the folder by the kernel's own reckoning.
func FuzzList(f *testing.F) {
	parent, err := filepath.EvalSymlinks(f.TempDir())
	must(f, err)
	dir := mkdir(f, parent, "media")
	mkdir(f, parent, "sibling", marker)
	mkdir(f, dir, "a", "b", "c")
	mkdir(f, dir, "%2e%2e", "．．")
	write(f, filepath.Join(dir, "a", "file"), "x")
	must(f, os.Symlink("../../sibling", filepath.Join(dir, "a", "out")))
	must(f, os.Symlink("/etc", filepath.Join(dir, "etc")))
	r := open(f, dir)
	link := filepath.Join(dir, "a", "link")

	for _, p := range slices.Concat(badPaths, []string{".", "a", "a/b/c", "a/link", "a/link/b", "a/link/..", "a/out", "etc", "%2e%2e/．．", "a/file"}) {
		for _, target := range []string{"b", "..", "../..", "../../sibling", "../../media", "/", "b/../../../sibling"} {
			f.Add(p, target)
		}
	}
	f.Fuzz(func(t *testing.T, p, target string) {
		_ = os.Remove(link) // missing if the last target was refused
		linked := os.Symlink(target, link) == nil
		for _, q := range []string{p, "a", "a/link", "a/link/" + p} {
			list, err := r.List("media", q)
			if err != nil {
				if list != nil || strings.Contains(err.Error(), dir) {
					t.Errorf("%q: %v with entries %v", q, err, list)
				}
				continue
			}
			if !ValidPath(q) {
				t.Errorf("%q was listed", q)
			}
			real, err := filepath.EvalSymlinks(filepath.Join(dir, q))
			if err != nil || (real != dir && !strings.HasPrefix(real, dir+"/")) {
				t.Errorf("%q (link to %q, made: %v) listed %q, outside the folder: %v", q, target, linked, real, err)
			}
			for _, e := range list {
				if e.Kind == Link && e != (Entry{Name: e.Name, Kind: Link}) {
					t.Errorf("%q: details of a link that leads out: %+v", q, e)
				}
				if strings.Contains(e.Name, marker) {
					t.Errorf("%q lists %q", q, e.Name)
				}
			}
		}
	})
}
