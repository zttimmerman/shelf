package fsroot

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// fakeLandlock is a kernel that answers as told and notes what it is asked.
type fakeLandlock struct {
	version  int
	fail     map[string]syscall.Errno // by call
	holds    error                    // what the self-test read gets after the restriction
	readable error                    // and before it

	calls   []string
	handled uint64
	rules   map[string]uint64 // the path behind each rule's descriptor to its rights
	on      bool
}

func (k *fakeLandlock) call(name string) syscall.Errno {
	k.calls = append(k.calls, name)
	return k.fail[name]
}

func (k *fakeLandlock) abi() (int, syscall.Errno) { return k.version, k.call("abi") }

func (k *fakeLandlock) createRuleset(handled uint64) (int, syscall.Errno) {
	k.handled = handled
	return -1, k.call("create")
}

func (k *fakeLandlock) addRule(_ int, rights uint64, fd int32) syscall.Errno {
	p, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(fd)))
	if err != nil {
		return syscall.EBADF
	}
	k.rules[p] = rights
	return k.call("add")
}

func (k *fakeLandlock) noNewPrivs() syscall.Errno { return k.call("privs") }

func (k *fakeLandlock) restrictSelf(int) syscall.Errno {
	errno := k.call("restrict")
	k.on = errno == 0
	return errno
}

func (k *fakeLandlock) selfTest() error {
	k.calls = append(k.calls, "read")
	err := k.readable
	if k.on {
		err = k.holds
	}
	if err == nil {
		return nil
	}
	return &fs.PathError{Op: "open", Path: "/proc/self/exe", Err: err}
}

// landlockEnv is a view-only and a modify folder, a config file and a state
// directory.
type landlockEnv struct {
	roots                       *Roots
	view, modify, config, state string
	configFile, privateSibling  string
}

func newLandlockEnv(t *testing.T, base string) landlockEnv {
	t.Helper()
	base, err := filepath.EvalSymlinks(base)
	must(t, err)
	e := landlockEnv{view: mkdir(t, base, "view"), modify: mkdir(t, base, "modify"), config: mkdir(t, base, "config")}
	e.state = mkdir(t, e.config, "state")
	e.privateSibling = mkdir(t, e.config, "tailscale")
	e.configFile = filepath.Join(e.config, "shelf.toml")
	write(t, e.configFile, "x")
	roots, problems := Open(e.configFile, e.state, []Folder{{Name: "view", Path: e.view}, {Name: "modify", Path: e.modify, Writable: true}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	t.Cleanup(func() { _ = roots.Close() })
	e.roots = roots
	return e
}

func (e landlockEnv) run(k *fakeLandlock) (map[string]any, int, error) {
	k.rules = map[string]uint64{}
	var buf bytes.Buffer
	err := e.roots.restrict(slog.New(slog.NewJSONHandler(&buf, nil)), k, k.selfTest, e.configFile, e.state)
	line := map[string]any{}
	_ = json.Unmarshal(buf.Bytes(), &line) // fails, and leaves the wrong fields, unless there is one line
	return line, strings.Count(buf.String(), "\n"), err
}

// TestLandlockOutcomes covers each row of the ADR's startup table.
func TestLandlockOutcomes(t *testing.T) {
	const all = "abi create add add add add read privs restrict read"
	fail := func(call string, errno syscall.Errno) map[string]syscall.Errno {
		return map[string]syscall.Errno{call: errno}
	}
	for name, c := range map[string]struct {
		k          fakeLandlock
		level, msg string
		want       string // in the line's step, reason or error
		calls      string
	}{
		"enforced":               {fakeLandlock{holds: syscall.EACCES}, "INFO", "landlock enforced", "", all},
		"no syscalls":            {fakeLandlock{fail: fail("abi", syscall.ENOSYS)}, "WARN", "landlock unavailable", "built without", "abi"},
		"not enabled":            {fakeLandlock{fail: fail("abi", syscall.EOPNOTSUPP)}, "WARN", "landlock unavailable", "not enabled at boot", "abi"},
		"seccomp":                {fakeLandlock{fail: fail("abi", syscall.EPERM)}, "WARN", "landlock unavailable", "seccomp", "abi"},
		"other errno":            {fakeLandlock{fail: fail("abi", syscall.EINVAL)}, "ERROR", "landlock failed", "version", "abi"},
		"create fails":           {fakeLandlock{fail: fail("create", syscall.EINVAL)}, "ERROR", "landlock failed", "create the rule set", "abi create"},
		"create unsupported":     {fakeLandlock{fail: fail("create", syscall.ENOSYS)}, "ERROR", "landlock failed", "create the rule set", "abi create"},
		"rule fails":             {fakeLandlock{fail: fail("add", syscall.EINVAL)}, "ERROR", "landlock failed", "add the rule for folder 1", "abi create add"},
		"self-test unreadable":   {fakeLandlock{readable: syscall.EACCES, holds: syscall.EACCES}, "ERROR", "landlock failed", "before the restriction", "abi create add add add add read"},
		"no_new_privs fails":     {fakeLandlock{fail: fail("privs", syscall.EPERM)}, "ERROR", "landlock failed", "no_new_privs", "abi create add add add add read privs"},
		"restrict fails":         {fakeLandlock{fail: fail("restrict", syscall.E2BIG)}, "ERROR", "landlock failed", "restrict the process", "abi create add add add add read privs restrict"},
		"cgo binary":             {fakeLandlock{fail: fail("restrict", syscall.ENOTSUP)}, "ERROR", "landlock failed", "restrict the process", "abi create add add add add read privs restrict"},
		"read still works":       {fakeLandlock{}, "ERROR", "landlock not enforced", "succeeded", all},
		"read fails another way": {fakeLandlock{holds: syscall.ENOENT}, "ERROR", "landlock not enforced", "another way", all},
		"read answers EPERM":     {fakeLandlock{holds: syscall.EPERM}, "ERROR", "landlock not enforced", "another way", all},
	} {
		t.Run(name, func(t *testing.T) {
			e := newLandlockEnv(t, t.TempDir())
			c.k.version = 5
			line, n, err := e.run(&c.k)
			if n != 1 || line["level"] != c.level || line["msg"] != c.msg {
				t.Errorf("%d log lines: %v, want one %s %q", n, line, c.level, c.msg)
			}
			said := false
			for _, key := range []string{"step", "reason", "error"} {
				s, _ := line[key].(string)
				said = said || strings.Contains(s, c.want)
			}
			if !said {
				t.Errorf("the line does not say %q: %v", c.want, line)
			}
			if (err != nil) != (c.level == "ERROR") {
				t.Errorf("Restrict returned %v", err)
			}
			if got := strings.Join(c.k.calls, " "); got != c.calls {
				t.Errorf("calls %q, want %q", got, c.calls)
			}
			for _, errno := range c.k.fail {
				if line["errno"] != float64(errno) {
					t.Errorf("errno %v, want %d", line["errno"], errno)
				}
			}
			if c.level == "INFO" && (line["abi"] != 5.0 || line["rules"] != 4.0) {
				t.Errorf("ABI and rule count: %v", line)
			}
		})
	}
}

// TestLandlockRules writes the ADR's rule table out by bit.
func TestLandlockRules(t *testing.T) {
	const (
		abi1    = 0x1fff
		read    = 1<<2 | 1<<3
		write1  = read | 1<<1 | 1<<5 | 1<<4 | 1<<8 | 1<<7
		refer   = 1 << 13
		trunc   = 1 << 14
		ioctl   = 1 << 15
		newest5 = abi1 | refer | trunc | ioctl
	)
	for abi, c := range map[int]struct{ handled, write uint64 }{
		1: {abi1, write1},
		2: {abi1 | refer, write1 | refer},
		3: {abi1 | refer | trunc, write1 | refer | trunc},
		4: {abi1 | refer | trunc, write1 | refer | trunc},
		5: {newest5, write1 | refer | trunc},
		9: {newest5, write1 | refer | trunc},
	} {
		e := newLandlockEnv(t, t.TempDir())
		k := &fakeLandlock{version: abi, holds: syscall.EACCES}
		if _, _, err := e.run(k); err != nil {
			t.Fatal(err)
		}
		if k.handled != c.handled {
			t.Errorf("ABI %d: handled %#x, want %#x", abi, k.handled, c.handled)
		}
		want := map[string]uint64{e.view: read, e.modify: c.write, e.configFile: 1 << 2, e.state: c.write}
		if len(k.rules) != len(want) {
			t.Errorf("ABI %d: rules %v, want %v", abi, k.rules, want)
		}
		for p, rights := range want {
			if k.rules[p] != rights {
				t.Errorf("ABI %d: %s: rights %#x, want %#x", abi, p, k.rules[p], rights)
			}
		}
	}
}

func TestLandlockMissingPaths(t *testing.T) {
	e := newLandlockEnv(t, t.TempDir())
	must(t, os.Remove(e.state))
	line, _, err := e.run(&fakeLandlock{version: 5, holds: syscall.EACCES})
	if err != nil || line["rules"] != 3.0 {
		t.Errorf("no state directory: %v, %v; want 3 rules and no error", line, err)
	}
	must(t, os.Remove(e.configFile))
	line, _, err = e.run(&fakeLandlock{version: 5, holds: syscall.EACCES})
	if err == nil || line["step"] != "open the config file" || strings.Contains(line["error"].(string), e.config) {
		t.Errorf("no config file: %v, %v", line, err)
	}
}

// TestLandlockEnforced restricts this process for good, so it runs only when
// deploy/ci/check-landlock.sh asks, alone, on a kernel with Landlock. Its files
// are in the script's directory, as the test could not remove them. It needs
// CGO_ENABLED=0.
func TestLandlockEnforced(t *testing.T) {
	base := os.Getenv("SHELF_LANDLOCK_DIR")
	if base == "" {
		t.Skip("SHELF_LANDLOCK_DIR is not set; deploy/ci/check-landlock.sh runs this")
	}
	e := newLandlockEnv(t, base)
	outside := filepath.Join(base, "outside")
	secret := filepath.Join(e.privateSibling, "tailscaled.state")
	for _, p := range []string{outside, secret, filepath.Join(e.view, "f"), filepath.Join(e.modify, "f"), filepath.Join(e.state, "f")} {
		write(t, p, "x")
	}
	must(t, os.Symlink(outside, filepath.Join(e.modify, "link")))

	// Threads from before the restriction, which it must cover too.
	const threads = 8
	begin, results := make(chan struct{}), make(chan error, threads)
	var ready sync.WaitGroup
	ready.Add(threads)
	for range threads {
		go func() {
			runtime.LockOSThread()
			ready.Done()
			<-begin
			results <- tryOpen(outside, syscall.O_RDONLY)
		}()
	}
	ready.Wait()

	if err := e.roots.Restrict(slog.New(slog.NewJSONHandler(os.Stdout, nil)), e.configFile, e.state); err != nil {
		t.Fatal(err)
	}
	close(begin)
	for range threads {
		if err := <-results; err != syscall.EACCES {
			t.Errorf("another thread reads outside the rule set: %v", err)
		}
	}

	const create = syscall.O_WRONLY | syscall.O_CREAT
	for _, c := range []struct {
		path  string
		flags int
		ok    bool
	}{
		{outside, syscall.O_RDONLY, false},
		{"/etc/passwd", syscall.O_RDONLY, false},
		{filepath.Join(e.modify, "link"), syscall.O_RDONLY, false},
		{secret, syscall.O_RDONLY, false},
		{e.config, syscall.O_RDONLY | syscall.O_DIRECTORY, false},
		{filepath.Join(e.config, "new"), create, false},
		{e.configFile, syscall.O_RDONLY, true},
		{e.configFile, syscall.O_WRONLY, false},
		{e.view, syscall.O_RDONLY | syscall.O_DIRECTORY, true},
		{filepath.Join(e.view, "f"), syscall.O_RDONLY, true},
		{filepath.Join(e.view, "f"), syscall.O_WRONLY, false},
		{filepath.Join(e.view, "new"), create, false},
		{filepath.Join(e.modify, "f"), syscall.O_RDWR, true},
		{filepath.Join(e.modify, "new"), create, true},
		{filepath.Join(e.state, "f"), syscall.O_WRONLY | syscall.O_APPEND, true},
		{filepath.Join(e.state, "new"), create, true},
	} {
		err := tryOpen(c.path, c.flags)
		if c.ok && err != nil || !c.ok && err != syscall.EACCES {
			t.Errorf("open %s with flags %#x: %v, want allowed: %v", c.path, c.flags, err, c.ok)
		}
	}
	for what, err := range map[string]error{
		"remove a view-only file": syscall.Unlink(filepath.Join(e.view, "f")),
		"make a symlink":          syscall.Symlink("f", filepath.Join(e.modify, "s")),
		"make a FIFO":             syscall.Mkfifo(filepath.Join(e.modify, "p"), 0o600),
	} {
		if err != syscall.EACCES {
			t.Errorf("%s: %v, want EACCES", what, err)
		}
	}

	list, err := e.roots.List(t.Context(), "view", ".", 100)
	if err != nil || !slices.ContainsFunc(list.Entries, func(e Entry) bool { return e.Name == "f" && e.Size == 1 }) {
		t.Errorf("a folder can no longer be listed: %v, %v", list, err)
	}
}

// tryOpen makes the system call directly, past os.Root and package os.
func tryOpen(p string, flags int) error {
	fd, err := syscall.Open(p, flags|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	return syscall.Close(fd)
}

// TestRealABIQuery only asks, so it restricts nothing. Whatever kernel runs it
// must give an answer Shelf knows.
func TestRealABIQuery(t *testing.T) {
	abi, errno := linuxLandlock{}.abi()
	if errno == 0 && abi < 1 || errno != 0 && unavailable(errno) == "" {
		t.Errorf("ABI %d, %v", abi, errno)
	}
	if errno != 0 {
		r := open(t, t.TempDir())
		if err := r.Restrict(slog.New(slog.NewJSONHandler(io.Discard, nil)), "", ""); err != nil {
			t.Errorf("Shelf would not start on a kernel without Landlock: %v", err)
		}
	}
}
