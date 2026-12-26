package fsroot

import (
	"errors"
	"log/slog"
	"os"
	"strconv"
	"syscall"
)

// Landlock file-system rights (LANDLOCK_ACCESS_FS_*).
const (
	accessWriteFile  = 1 << 1
	accessReadFile   = 1 << 2
	accessReadDir    = 1 << 3
	accessRemoveDir  = 1 << 4
	accessRemoveFile = 1 << 5
	accessMakeDir    = 1 << 7
	accessMakeReg    = 1 << 8
	accessABI1       = 1<<13 - 1 // every right of ABI 1
	accessRefer      = 1 << 13   // from ABI 2
	accessTruncate   = 1 << 14   // from ABI 3
	accessIoctlDev   = 1 << 15   // from ABI 5

	readRights  = accessReadFile | accessReadDir
	writeRights = readRights | accessWriteFile | accessRemoveFile | accessRemoveDir | accessMakeReg | accessMakeDir | accessRefer | accessTruncate
)

// errLandlock means that Restrict refused; the log says why.
var errLandlock = errors.New("landlock is only half working")

// landlock is the kernel's side of Restrict. linuxLandlock makes the real
// calls; tests use a fake.
type landlock interface {
	abi() (int, syscall.Errno)
	createRuleset(handled uint64) (int, syscall.Errno)
	addRule(ruleset int, rights uint64, fd int32) syscall.Errno
	noNewPrivs() syscall.Errno
	restrictSelf(ruleset int) syscall.Errno
}

// rule allows rights beneath the open file or directory f.
type rule struct {
	what   string // for the log
	f      *os.File
	rights uint64
}

// Restrict puts Landlock under the open folders, for the whole process and for
// good (Landlock ADR). From then on Shelf can reach only the folders,
// configFile, which it can only read, and stateDir. A stateDir that does not
// exist gets no rule, so one made later works only after a restart.
//
// Restrict checks that the kernel holds to it, and logs the outcome. A kernel
// that cannot give Landlock is not an error; one that gives half of it is.
func (r *Roots) Restrict(log *slog.Logger, configFile, stateDir string) error {
	return r.restrict(log, linuxLandlock{}, readSelf, configFile, stateDir)
}

func (r *Roots) restrict(log *slog.Logger, k landlock, selfTest func() error, configFile, stateDir string) error {
	refuse := func(step string, err error) error {
		attrs := []any{"step", step, "error", err.Error()}
		if errno, ok := errors.AsType[syscall.Errno](err); ok {
			attrs = append(attrs, "errno", int(errno))
		}
		log.Error("landlock failed", attrs...)
		return errLandlock
	}

	abi, errno := k.abi()
	if errno != 0 {
		reason := unavailable(errno)
		if reason == "" {
			return refuse("ask the kernel for its Landlock version", errno)
		}
		log.Warn("landlock unavailable", "reason", reason, "errno", int(errno),
			"effect", "os.Root is the only filesystem boundary")
		return nil
	}

	rules, step, err := r.rules(configFile, stateDir)
	defer func() {
		for _, x := range rules {
			_ = x.f.Close() // nothing was written
		}
	}()
	if err != nil {
		return refuse(step, err)
	}

	handled := handledRights(abi)
	set, errno := k.createRuleset(handled)
	if errno != 0 {
		return refuse("create the rule set", errno)
	}
	defer func() { _ = syscall.Close(set) }()
	for _, x := range rules {
		// #nosec G115 -- a descriptor is an int32 in the kernel
		if errno := k.addRule(set, x.rights&handled, int32(x.f.Fd())); errno != 0 {
			return refuse("add the rule for "+x.what, errno)
		}
	}
	// A target that could not be read anyway would pass the test below.
	if err := selfTest(); err != nil {
		return refuse("read the self-test file before the restriction", cause(err))
	}
	if errno := k.noNewPrivs(); errno != 0 {
		return refuse("set no_new_privs", errno)
	}
	if errno := k.restrictSelf(set); errno != 0 {
		return refuse("restrict the process", errno)
	}

	if err := selfTest(); !errors.Is(err, syscall.EACCES) {
		result := "the self-test read succeeded"
		if err != nil {
			result = "the self-test read failed another way: " + cause(err).Error()
		}
		log.Error("landlock not enforced", "error", result)
		return errLandlock
	}
	log.Info("landlock enforced", "abi", abi, "rules", len(rules))
	return nil
}

// rules opens what the rule set allows. After an error, step says what failed
// and the rules hold what is open so far.
func (r *Roots) rules(configFile, stateDir string) (rules []rule, step string, err error) {
	for i, f := range r.folders {
		what := "folder " + strconv.Itoa(i+1)
		d, err := f.root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY, 0)
		if err != nil {
			return rules, "open " + what, cause(err)
		}
		rights := uint64(readRights)
		if f.Writable {
			rights = writeRights
		}
		rules = append(rules, rule{what, d, rights})
	}

	// A rule on a file may hold only rights that apply to files.
	c, err := os.OpenFile(configFile, oPath, 0) // #nosec G304 -- the operator's -config, never a request's path
	if err != nil {
		return rules, "open the config file", cause(err)
	}
	rules = append(rules, rule{"the config file", c, accessReadFile})

	// The audit log has already reported a state directory it cannot use.
	if s, err := os.OpenFile(stateDir, oPath|syscall.O_DIRECTORY, 0); err == nil { // #nosec G304 -- next to the operator's -config
		rules = append(rules, rule{"the state directory", s, writeRights})
	}
	return rules, "", nil
}

// handledRights are the rights the ABI knows, all denied where no rule allows
// them. An ABI newer than 5 counts as 5.
func handledRights(abi int) uint64 {
	rights := uint64(accessABI1)
	if abi >= 2 {
		rights |= accessRefer
	}
	if abi >= 3 {
		rights |= accessTruncate
	}
	if abi >= 5 {
		rights |= accessIoctlDev
	}
	return rights
}

// unavailable says why the kernel cannot give Landlock, or "" if the errno does
// not mean that.
func unavailable(errno syscall.Errno) string {
	switch errno {
	case syscall.ENOSYS:
		return "the kernel was built without Landlock, or a seccomp filter hides it"
	case syscall.EOPNOTSUPP:
		return "the kernel has Landlock, but it was not enabled at boot"
	case syscall.EPERM:
		return "a seccomp filter, such as the container runtime's, refused the syscall"
	}
	return ""
}

// readSelf opens Shelf's own binary, which no rule should allow.
func readSelf() error {
	f, err := os.Open("/proc/self/exe")
	if err != nil {
		return err
	}
	return f.Close()
}
