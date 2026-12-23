// Command landlock-probe reports whether Landlock works in the process it runs
// in: the kernel, the Landlock ABI version or the reason it is unavailable,
// and whether a rule set is actually enforced.
//
// It makes the Landlock calls directly with raw syscalls from the standard
// library. It starts no other program (Shelf INV-02) and has no dependencies
// (INV-15). Build it with CGO_ENABLED=0: syscall.AllThreadsSyscall, which
// applies the restriction to every thread, refuses to run in a cgo binary.
//
// Exit status: 0 when Landlock is available and enforced, 1 when it is
// unavailable (ENOSYS, EOPNOTSUPP or EPERM), 2 when it is available but the
// enforcement check failed, 3 when the ABI query fails with any other errno.
package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// Landlock syscall numbers are the same on every Linux architecture.
const (
	sysLandlockCreateRuleset = 444
	sysLandlockRestrictSelf  = 446

	landlockCreateRulesetVersion = 1 << 0 // flag: return the ABI version
	accessFSReadFile             = 1 << 2 // LANDLOCK_ACCESS_FS_READ_FILE, ABI 1

	prSetNoNewPrivs = 38
)

func main() {
	fmt.Println("landlock-probe 1")
	fmt.Println("kernel:", kernel())
	fmt.Printf("uid: %d gid: %d\n", syscall.Getuid(), syscall.Getgid())
	status, _ := readSmall("/proc/self/status")
	fmt.Println("no_new_privs:", field(status, "NoNewPrivs"))
	fmt.Println("seccomp:", seccomp(field(status, "Seccomp")))
	fmt.Println("lsm:", lsm())
	fmt.Println("kernel_symbols:", kernelSymbols())

	abi, errno := abiVersion()
	if errno != 0 {
		if !unavailable(errno) {
			fmt.Println("abi: error")
			fmt.Printf("reason: %s (%s)\n", reason(errno), errnoName(errno))
			fmt.Println("result: error, Landlock state unknown")
			os.Exit(3)
		}
		fmt.Println("abi: unavailable")
		fmt.Printf("reason: %s (%s)\n", reason(errno), errnoName(errno))
		fmt.Println("result: unavailable")
		os.Exit(1)
	}
	fmt.Println("abi:", abi)

	if msg, ok := enforce(); !ok {
		fmt.Println("enforce: failed:", msg)
		fmt.Printf("result: available abi=%d, not enforced\n", abi)
		os.Exit(2)
	} else {
		fmt.Println("enforce: ok:", msg)
	}
	fmt.Printf("result: available abi=%d, enforced\n", abi)
}

// abiVersion asks the kernel for the highest Landlock ABI it supports.
func abiVersion() (int, syscall.Errno) {
	r, _, errno := syscall.Syscall(sysLandlockCreateRuleset, 0, 0, landlockCreateRulesetVersion)
	if errno != 0 {
		return 0, errno
	}
	return int(r), 0
}

// enforce restricts the whole process with a rule set that handles file reads
// and allows none, then checks that reading the probe's own binary, which
// worked a moment before, is now refused with EACCES. It must run last: after
// it the process can read no file.
func enforce() (string, bool) {
	exe, err := readlink("/proc/self/exe")
	if err != nil {
		return "cannot find own binary: " + err.Error(), false
	}
	if err := openRead(exe); err != nil {
		return "baseline read of " + exe + " failed: " + err.Error(), false
	}

	// struct landlock_ruleset_attr, ABI 1 layout: handled_access_fs only.
	attr := uint64(accessFSReadFile)
	fd, _, errno := syscall.Syscall(sysLandlockCreateRuleset,
		uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return "landlock_create_ruleset: " + errnoName(errno), false
	}
	defer syscall.Close(int(fd))

	if _, _, errno := syscall.AllThreadsSyscall(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0); errno != 0 {
		return "prctl(PR_SET_NO_NEW_PRIVS): " + errnoName(errno), false
	}
	if _, _, errno := syscall.AllThreadsSyscall(sysLandlockRestrictSelf, fd, 0, 0); errno != 0 {
		return "landlock_restrict_self: " + errnoName(errno), false
	}

	err = openRead(exe)
	switch {
	case err == syscall.EACCES:
		return "read of " + exe + " refused with EACCES after landlock_restrict_self", true
	case err == nil:
		return "read of " + exe + " still allowed after landlock_restrict_self", false
	default:
		return "read of " + exe + " failed with " + err.Error() + ", expected EACCES", false
	}
}

// unavailable reports whether an ABI-query errno means the kernel cannot give
// Landlock, the best-effort case. Any other errno is an error.
func unavailable(errno syscall.Errno) bool {
	return errno == syscall.ENOSYS || errno == syscall.EOPNOTSUPP || errno == syscall.EPERM
}

func reason(errno syscall.Errno) string {
	switch errno {
	case syscall.ENOSYS:
		return "the kernel has no Landlock syscalls (built without CONFIG_SECURITY_LANDLOCK), or a seccomp filter answers ENOSYS for them"
	case syscall.EOPNOTSUPP:
		return "Landlock is built into the kernel but not enabled at boot (missing from the lsm= boot parameter or CONFIG_LSM)"
	case syscall.EPERM:
		return "a seccomp filter, such as the container runtime's default profile, refused the syscall"
	default:
		return "unexpected error from landlock_create_ruleset"
	}
}

func errnoName(errno syscall.Errno) string {
	names := map[syscall.Errno]string{
		syscall.ENOSYS: "ENOSYS", syscall.EOPNOTSUPP: "EOPNOTSUPP", syscall.EPERM: "EPERM",
		syscall.EACCES: "EACCES", syscall.EINVAL: "EINVAL", syscall.E2BIG: "E2BIG",
		syscall.EFAULT: "EFAULT", syscall.ENOMEM: "ENOMEM", syscall.EBADF: "EBADF",
	}
	if n, ok := names[errno]; ok {
		return fmt.Sprintf("%s, errno %d", n, int(errno))
	}
	if msg := errno.Error(); msg != fmt.Sprintf("errno %d", int(errno)) {
		return fmt.Sprintf("%s, errno %d", msg, int(errno))
	}
	return fmt.Sprintf("errno %d", int(errno))
}

func kernel() string {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return "unknown: " + err.Error()
	}
	return cstr(u.Release[:]) + " (" + cstr(u.Machine[:]) + ")"
}

func cstr(b []int8) string {
	s := make([]byte, 0, len(b))
	for _, c := range b {
		if c == 0 {
			break
		}
		s = append(s, byte(c))
	}
	return string(s)
}

func seccomp(mode string) string {
	switch mode {
	case "0":
		return "0 (none)"
	case "1":
		return "1 (strict)"
	case "2":
		return "2 (filter)"
	default:
		return mode
	}
}

func lsm() string {
	b, err := readSmall("/sys/kernel/security/lsm")
	if err != nil {
		return "unreadable: " + err.Error()
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		return s
	}
	return "empty"
}

// kernelSymbols tells a kernel built without Landlock from one where only a
// seccomp filter blocks it, from the Landlock symbols in /proc/kallsyms.
func kernelSymbols() string {
	fd, err := syscall.Open("/proc/kallsyms", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "unreadable: " + err.Error()
	}
	defer syscall.Close(fd)
	return classifySymbols(func(b []byte) (int, error) { return syscall.Read(fd, b) })
}

// classifySymbols reads /proc/kallsyms text through read, which works like
// syscall.Read, splits it into lines and classifies their Landlock symbols. It
// does no I/O of its own. A read error before any Landlock symbol is counted
// is reported as unreadable; after that, the symbols so far are classified.
func classifySymbols(read func([]byte) (int, error)) string {
	var c symbolCounter
	buf := make([]byte, 64<<10)
	var rest []byte
	for {
		n, err := read(buf)
		if err != nil {
			if c.weak == 0 && c.strong == 0 {
				return "unreadable: " + err.Error()
			}
			break
		}
		if n == 0 {
			break
		}
		data := append(rest, buf[:n]...)
		for {
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				break
			}
			c.add(data[:i])
			data = data[i+1:]
		}
		rest = append(rest[:0:0], data...)
	}
	c.add(rest)
	return c.summary()
}

// symbolCounter counts Landlock symbols in /proc/kallsyms lines, which look
// like "ffffffff81234567 T landlock_add_rule". Without
// CONFIG_SECURITY_LANDLOCK the only Landlock symbols are the syscalls' weak
// "not implemented" stubs (type W or w); a kernel built with it also has
// strong (T, t, D, …) Landlock symbols.
type symbolCounter struct{ weak, strong int }

func (c *symbolCounter) add(line []byte) {
	f := bytes.Fields(line)
	if len(f) < 3 || !bytes.Contains(bytes.ToLower(f[2]), []byte("landlock")) {
		return
	}
	switch string(f[1]) {
	case "W", "w":
		c.weak++
	default:
		c.strong++
	}
}

func (c *symbolCounter) summary() string {
	switch {
	case c.weak == 0 && c.strong == 0:
		return "no Landlock symbols listed"
	case c.strong == 0:
		return fmt.Sprintf("%d weak syscall stubs, no Landlock code: the kernel is built without Landlock", c.weak)
	default:
		return fmt.Sprintf("%d Landlock symbols (%d weak): the kernel is built with Landlock", c.strong+c.weak, c.weak)
	}
}

func field(status []byte, key string) string {
	for _, line := range bytes.Split(status, []byte("\n")) {
		if k, v, ok := bytes.Cut(line, []byte(":")); ok && string(k) == key {
			return strings.TrimSpace(string(v))
		}
	}
	return "unknown"
}

// readSmall reads up to 64 KiB of a file with raw syscalls. It returns the
// open error, if any.
func readSmall(path string) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.Close(fd)
	buf := make([]byte, 64<<10)
	n := 0
	for n < len(buf) {
		m, err := syscall.Read(fd, buf[n:])
		if err != nil || m == 0 {
			break
		}
		n += m
	}
	return buf[:n], nil
}

func openRead(path string) error {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	return syscall.Close(fd)
}

func readlink(path string) (string, error) {
	buf := make([]byte, 4096)
	n, err := syscall.Readlink(path, buf)
	if err != nil {
		return "", err
	}
	return string(buf[:n]), nil
}
