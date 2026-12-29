package fsroot

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestPrivateMounts: a folder that is a mount of its own shows no parent that
// leads to a private directory, so only the mounts' sources tell (threat I1).
// Tests cannot mount, so the table is written out.
func TestPrivateMounts(t *testing.T) {
	const mounts = `10 1 0:69 / / rw,relatime - overlay overlay rw
20 10 0:45 /appdata/shelf /config rw,relatime - fuse.shfs shfs rw
21 20 0:45 /elsewhere/kept/state /config/state rw,relatime - fuse.shfs shfs rw
22 10 0:45 /repo/dev/shelf.toml /dev-config/shelf.toml ro,relatime - fuse.shfs shfs rw
30 10 0:45 /appdata /data/x ro,relatime - fuse.shfs shfs rw
31 10 0:45 /appdata/shelf /data/x ro,relatime - fuse.shfs shfs rw
32 10 0:45 /appdata/shelf/tailscale /data/x ro,relatime - fuse.shfs shfs rw
33 10 0:45 / /data/x ro,relatime - fuse.shfs shfs rw
34 10 0:45 /appdata/shelf-media /data/x ro,relatime - fuse.shfs shfs rw
35 10 0:46 /appdata/shelf /data/x ro,relatime - fuse.shfs shfs rw
36 10 0:45 /media /data/x ro,relatime - fuse.shfs shfs rw
40 10 0:45 /elsewhere /data/x ro,relatime - fuse.shfs shfs rw
41 10 0:45 /elsewhere/kept/state /data/x ro,relatime - fuse.shfs shfs rw
42 10 0:45 /elsewhere/kept/state/audit /data/x ro,relatime - fuse.shfs shfs rw
43 10 0:45 /elsewhere/kept/other /data/x ro,relatime - fuse.shfs shfs rw
50 10 0:45 /repo/dev /data/x ro,relatime - fuse.shfs shfs rw
51 10 0:45 /repo /data/x ro,relatime - fuse.shfs shfs rw
52 10 0:45 /repo/dev/sample /data/x ro,relatime - fuse.shfs shfs rw
`
	at := mounted(t, mounts)
	config, state := at("20", "/config"), at("21", "/config/state")
	install := privatePlaces{dirs: []place{config, config, at("20", "/config/state")}, file: []source{at("20", "/config/shelf.toml").source}}
	ownState := privatePlaces{dirs: []place{config, config, state}, file: install.file}
	// As in the dev stack: /dev-config is the container's own directory.
	ownFile := privatePlaces{dirs: []place{at("10", "/dev-config")}, file: []source{at("22", "/dev-config/shelf.toml").source}}

	for _, c := range []struct {
		name    string
		private privatePlaces
		mount   string
		path    string
		want    bool
	}{
		{"above", install, "30", "/data/x", true},
		{"the same", install, "31", "/data/x", true},
		{"below", install, "32", "/data/x", true},
		{"in a wider mount, above", install, "33", "/data/x/appdata", true},
		{"in a wider mount, the same", install, "33", "/data/x/appdata/shelf", true},
		{"in a wider mount, below", install, "33", "/data/x/appdata/shelf/tailscale", true},
		{"in a wider mount, apart", install, "33", "/data/x/media", false},
		{"name alike", install, "34", "/data/x", false},
		{"other device", install, "35", "/data/x", false},
		{"sibling", install, "36", "/data/x", false},
		{"above the state", ownState, "40", "/data/x", true},
		{"the state", ownState, "41", "/data/x", true},
		{"below the state", ownState, "42", "/data/x", true},
		{"beside the state", ownState, "43", "/data/x", false},
		{"holds the file", ownFile, "50", "/data/x", true},
		{"far above the file", ownFile, "51", "/data/x", true},
		{"beside the file", ownFile, "52", "/data/x", false},
	} {
		folder := at(c.mount, c.path)
		if got := c.private.exposedBy(folder); got != c.want {
			t.Errorf("%s: %v, want %v (%v)", c.name, got, c.want, folder.source)
		}
	}
}

// mountOf returns the ID of the mount that p is on.
func mountOf(t *testing.T, p string) string {
	t.Helper()
	fd, err := syscall.Open(p, oPath|syscall.O_CLOEXEC, 0)
	must(t, err)
	defer func() { _ = syscall.Close(fd) }()
	info, err := readProc("/proc/self/fdinfo/" + strconv.Itoa(fd))
	must(t, err)
	return mountID(info)
}

// TestOpenComparesMounts: Open itself uses the mount table. /proc stands for
// a folder that is a mount of its own; the table claims where it is from.
func TestOpenComparesMounts(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	config, good := mkdir(t, base, "config"), mkdir(t, base, "good")
	configFile, state := filepath.Join(config, "shelf.toml"), mkdir(t, config, "state")
	write(t, configFile, "")
	own := fmt.Sprintf("%s 1 0:45 /appdata %s rw - x x rw\n", mountOf(t, base), base)
	proc := func(source string) string {
		return own + fmt.Sprintf("%s 1 0:45 %s /proc rw - x x rw\n", mountOf(t, "/proc"), source)
	}
	const (
		refused = "must not contain"
		compare = "cannot compare the directory"
		check   = "cannot check where"
	)
	for name, c := range map[string]struct {
		table  string
		folder int // of the problem
		want   string
		nested []Nesting // if nothing is refused
	}{
		"apart":                    {proc("/media"), 0, "", nil},
		"in the other folder":      {proc("/appdata/good/x"), 0, "", []Nesting{{0, 1}}},
		"above":                    {proc("/"), 1, refused, nil},
		"the same":                 {proc("/appdata/config"), 1, refused, nil},
		"below":                    {proc("/appdata/config/tailscale"), 1, refused, nil},
		"folder's mount not there": {own, 1, compare, nil},
		"no mount there":           {"", -1, check, nil},
		"no table":                 {"-", -1, check, nil},
	} {
		t.Run(name, func(t *testing.T) {
			table := filepath.Join(t.TempDir(), "mountinfo")
			if c.table != "-" {
				write(t, table, c.table)
			}
			r, problems := openWith(table, configFile, state, []Folder{{Name: "ok", Path: good}, {Name: "secret-name", Path: "/proc"}})
			if c.want == "" {
				if len(problems) > 0 {
					t.Fatal(problems)
				}
				if got := r.Nested(); !slices.Equal(got, c.nested) {
					t.Errorf("nested: %v, want %v", got, c.nested)
				}
				must(t, r.Close())
				return
			}
			if r != nil || len(problems) != 1 || problems[0].Folder != c.folder || !strings.Contains(problems[0].Message, c.want) {
				t.Fatalf("%v, want one problem about folder %d with %q", problems, c.folder, c.want)
			}
			for _, secret := range []string{"/", "secret-name", filepath.Base(table)} {
				if strings.Contains(problems[0].Message, secret) {
					t.Errorf("the message holds %q: %s", secret, problems[0].Message)
				}
			}
		})
	}
}

// TestOpenComparesTree: a folder that holds a private directory on another
// filesystem is refused, though their sources have nothing in common. The table
// gives every mount as if it were at /, so /proc/sys need not be its own.
func TestOpenComparesTree(t *testing.T) {
	base := t.TempDir()
	link, table := filepath.Join(base, "link"), filepath.Join(base, "mountinfo")
	must(t, os.Symlink("/", link))
	write(t, table, fmt.Sprintf("%s 1 0:45 / / rw - x x rw\n%s 1 0:46 / / rw - x x rw\n", mountOf(t, "/"), mountOf(t, "/proc/sys")))
	r, problems := openWith(table, "/proc/sys/shelf.toml", "/proc/sys/state", []Folder{{Name: "x", Path: link}})
	if r != nil || len(problems) != 1 || problems[0].Folder != 0 || !strings.Contains(problems[0].Message, "must not contain") {
		t.Errorf("%v, want one problem that refuses the folder", problems)
	}
}

// TestPrivateConfigFile: the config file's own source is found, through links.
// Only a real mount makes it differ from its directory's.
func TestPrivateConfigFile(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	link := filepath.Join(mkdir(t, base, "config"), "shelf.toml")
	write(t, filepath.Join(mkdir(t, base, "real"), "a.toml"), "")
	must(t, os.Symlink("../real/a.toml", link))
	p, err := openPrivate(link, filepath.Join(base, "state"))
	defer p.close()
	must(t, err)
	at, err := p.places(fmt.Sprintf("%s 1 0:45 /disk %s rw - x x rw\n", mountOf(t, base), base))
	must(t, err)
	if want := (source{"0:45", "/disk/real/a.toml"}); len(at.file) != 1 || at.file[0] != want {
		t.Errorf("%v, want %v", at.file, want)
	}
}

// TestOpenProblemOrder: the problems are in the order of the folders, whichever
// step found them.
func TestOpenProblemOrder(t *testing.T) {
	base := t.TempDir()
	config := mkdir(t, base, "config")
	missing := filepath.Join(base, "missing")
	_, problems := Open(filepath.Join(config, "shelf.toml"), filepath.Join(config, "state"), []Folder{{Path: config}, {Path: missing}, {Path: base}})
	if len(problems) != 3 || problems[0].Folder != 0 || problems[1].Folder != 1 || problems[2].Folder != 2 {
		t.Errorf("%v, want one problem for each folder, in order", problems)
	}
}
