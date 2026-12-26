package fsroot

import (
	"syscall"
	"unsafe"
)

// This is the one file of Shelf that may import unsafe and make raw syscalls
// (INV-02). It holds the calls Landlock needs, which package syscall lacks, and
// nothing else (Landlock ADR). deploy/ci/check-lint-gates.sh pins it by SHA-256:
// any edit needs a new hash there and the author's review.

// The Landlock syscalls have the same numbers on every Linux architecture.
const (
	sysLandlockCreateRuleset = 444
	sysLandlockAddRule       = 445
	sysLandlockRestrictSelf  = 446

	createRulesetVersion = 1 << 0 // LANDLOCK_CREATE_RULESET_VERSION
	rulePathBeneath      = 1      // LANDLOCK_RULE_PATH_BENEATH
	prSetNoNewPrivs      = 38     // PR_SET_NO_NEW_PRIVS
)

// linuxLandlock makes the real calls.
type linuxLandlock struct{}

// abi returns the highest Landlock ABI the kernel has.
func (linuxLandlock) abi() (int, syscall.Errno) {
	r, _, errno := syscall.Syscall(sysLandlockCreateRuleset, 0, 0, createRulesetVersion)
	return int(r), errno
}

// createRuleset returns a descriptor for a new rule set that denies the handled
// file-system rights wherever no rule allows them.
func (linuxLandlock) createRuleset(handled uint64) (int, syscall.Errno) {
	// struct landlock_ruleset_attr as of ABI 1: handled_access_fs only.
	attr := struct{ handledAccessFS uint64 }{handled}
	// #nosec G103 -- the kernel reads the struct during the call, and keeps no pointer
	fd, _, errno := syscall.Syscall(sysLandlockCreateRuleset, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	return int(fd), errno
}

// addRule allows rights on the open file or directory fd, and on everything
// beneath it.
func (linuxLandlock) addRule(ruleset int, rights uint64, fd int32) syscall.Errno {
	// struct landlock_path_beneath_attr. The kernel's is packed: it reads the
	// first 12 bytes, which lie the same way here.
	attr := struct {
		allowedAccess uint64
		parentFD      int32
	}{rights, fd}
	// #nosec G103 -- the kernel reads the struct during the call, and keeps no pointer
	_, _, errno := syscall.Syscall6(sysLandlockAddRule, uintptr(ruleset), rulePathBeneath, uintptr(unsafe.Pointer(&attr)), 0, 0, 0)
	return errno
}

// noNewPrivs sets no_new_privs, which restrictSelf needs, on every thread.
func (linuxLandlock) noNewPrivs() syscall.Errno {
	_, _, errno := syscall.AllThreadsSyscall(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0)
	return errno
}

// restrictSelf applies the rule set to every thread, for good. In a cgo binary
// it fails with ENOTSUP.
func (linuxLandlock) restrictSelf(ruleset int) syscall.Errno {
	_, _, errno := syscall.AllThreadsSyscall(sysLandlockRestrictSelf, uintptr(ruleset), 0, 0)
	return errno
}
