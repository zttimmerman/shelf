package fsroot

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNested(t *testing.T) {
	base := t.TempDir()
	media := mkdir(t, base, "media")
	private := mkdir(t, media, "a b", "private")
	alike := mkdir(t, base, "media-not") // only the name is alike
	link := filepath.Join(base, "link")
	must(t, os.Symlink(private, link))

	for name, c := range map[string]struct {
		paths []string
		want  []Nesting
	}{
		"one":        {[]string{media}, nil},
		"apart":      {[]string{media, alike}, nil},
		"inside":     {[]string{media, private}, []Nesting{{0, 1}}},
		"other way":  {[]string{private, alike, media}, []Nesting{{2, 0}}},
		"by a link":  {[]string{media, link}, []Nesting{{0, 1}}},
		"same twice": {[]string{private, link}, []Nesting{{0, 1}, {1, 0}}},
	} {
		config := t.TempDir()
		var folders []Folder
		for _, p := range c.paths {
			folders = append(folders, Folder{Path: p})
		}
		r, problems := Open(filepath.Join(config, "shelf.toml"), filepath.Join(config, "state"), folders)
		if len(problems) > 0 {
			t.Fatal(name, problems)
		}
		if got := r.Nested(); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		must(t, r.Close())
	}
}

// mounted returns a function that gives the place of the path p on the mount
// with the given ID in the table mounts. No two places share a parent, so only
// their sources can show that one is inside the other.
func mounted(t *testing.T, mounts string) func(id, p string) place {
	t.Helper()
	var ino uint64
	return func(id, p string) place {
		t.Helper()
		s, ok := findSource(mounts, id, p)
		if !ok {
			t.Fatalf("%s is not on mount %s", p, id)
		}
		ino++
		return place{[]dirID{{ino: ino}}, s}
	}
}

// TestNestedMounts: a container gets each folder as its own mount, so the inner
// one's parents do not lead to the outer one. Tests cannot mount, so the table
// is written out.
func TestNestedMounts(t *testing.T) {
	const mounts = `10 1 0:69 / / rw,relatime - overlay overlay rw
11 10 0:45 /media /data/media ro,relatime master:3 - fuse.shfs shfs rw
12 10 0:45 /media/my\040private /data/private ro,relatime - fuse.shfs shfs rw
13 10 0:45 /media-not /data/media-not ro,relatime - fuse.shfs shfs rw
14 10 0:46 /media/other /data/other ro,relatime - fuse.shfs shfs rw
15 10 0:45 / /data/all ro,relatime - fuse.shfs shfs rw
` + "16 10 0:45 /media/a\u00a0b\u3000c /data/d\u00a0e\u3000f ro,relatime - fuse.shfs shfs rw\n" // the kernel does not escape these spaces
	at := mounted(t, mounts)
	media := at("11", "/data/media")
	for _, c := range []struct {
		name         string
		inner, outer place
		want         bool
	}{
		{"own mount", at("12", "/data/private"), media, true},
		{"below its own mount", at("12", "/data/private/x"), media, true},
		{"other Unicode spaces", at("16", "/data/d\u00a0e\u3000f"), media, true},
		{"the other way", media, at("12", "/data/private"), false},
		{"name alike", at("13", "/data/media-not"), media, false},
		{"other filesystem", at("14", "/data/other"), media, false},
		{"whole filesystem", media, at("15", "/data/all"), true},
		{"through the whole filesystem", at("15", "/data/all/media/x"), media, true},
	} {
		if got := c.inner.inside(c.outer); got != c.want {
			t.Errorf("%s: %v (%v in %v)", c.name, got, c.inner.source, c.outer.source)
		}
	}
	if got := at("12", "/data/private/x").path; got != "/media/my private/x" {
		t.Errorf("source path %q", got)
	}
	for _, id := range []string{"", "1", "99"} {
		if s, ok := findSource(mounts, id, "/data/media"); ok {
			t.Errorf("mount %q found: %v", id, s)
		}
	}
}
