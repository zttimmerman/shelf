// Package state owns Shelf's own files, in the state directory next to the
// config file. It is an INV-01 exception, and no path it uses ever comes from
// a request.
package state

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// The audit folder, inside the state directory. docs/audit.md is the contract.
const (
	auditDir  = "audit"
	auditLive = "audit.jsonl"
	auditLock = "lock"

	// liveFlags are the only flags the live file is ever opened with, plus
	// O_EXCL on the first open after a rotation (INV-13).
	liveFlags = os.O_WRONLY | os.O_APPEND | os.O_CREATE
)

// auditLimits are fixed by the audit rotation ADR. Only tests use others.
type auditLimits struct {
	file  int64 // largest live file, in bytes
	keep  int   // rotated files kept
	entry int   // largest line, in bytes, its newline included
}

var defaultLimits = auditLimits{file: 10 << 20, keep: 9, entry: 64 << 10}

// StepError is a failed audit file step. docs/audit.md lists the step names.
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return e.Step + ": " + e.Err.Error() }
func (e *StepError) Unwrap() error { return e.Err }

// Audit is the file side of the audit log: one locked folder, with one
// append-only live file that is rotated by size.
//
// Each step that is due has a field that says so, and only its success clears
// it. ready does whatever is due, so the first start, the retry of a failed
// step and the recovery from a failed start are the same code.
type Audit struct {
	stateDir string
	log      *slog.Logger
	limits   auditLimits

	// Set only by this package's tests.
	fault func(step string) error
	write func(f *os.File, b []byte) (int, error)

	mu     sync.Mutex
	closed bool
	off    bool // the start failed, and no retry has worked yet

	dir  *os.Root // the audit folder; nil: due
	lock *os.File // held until Close; nil: due
	live *os.File // nil: due
	size int64    // of live

	fresh       bool // the next open is the first after a rotation's rename
	dirSyncDue  bool
	rotateDue   bool
	lastByteDue bool
	pruneDue    bool
	postSyncDue bool
	newline     bool // the next line starts with \n, to end a torn one
}

// OpenAudit opens the audit files in stateDir/audit and takes their lock. It
// never fails: if a step does, it logs one error naming the step, and each
// Append tries again.
func OpenAudit(stateDir string, log *slog.Logger) *Audit {
	a := newAudit(stateDir, log)
	a.start()
	return a
}

func newAudit(stateDir string, log *slog.Logger) *Audit {
	return &Audit{stateDir: stateDir, log: log, limits: defaultLimits, write: (*os.File).Write}
}

func (a *Audit) start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.ready(); err != nil {
		a.off = true
		a.log.Error("audit file off, entries go to stdout only", "step", err.Step, "error", err.Err.Error())
	}
}

// Append writes one line, which ends in its only newline, to the live file and
// syncs it. Any error is a *StepError. The line is then not in the file, or,
// for the step postsync, may be; it must not be sent again.
func (a *Audit) Append(line []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.append(line); err != nil {
		return err // not a nil *StepError in an error
	}
	return nil
}

func (a *Audit) append(line []byte) *StepError {
	if a.closed {
		return &StepError{"open", os.ErrClosed}
	}
	if err := a.ready(); err != nil {
		return err
	}
	if a.off {
		a.off = false
		a.log.Info("audit file on again")
	}
	if len(line) > a.limits.entry {
		return &StepError{"size", fmt.Errorf("entry of %d bytes, the limit is %d", len(line), a.limits.entry)}
	}
	if a.size > 0 && a.size+int64(len(a.framed(line))) > a.limits.file {
		a.rotateDue = true
		if err := a.ready(); err != nil {
			return err
		}
	}

	line = a.framed(line) // again: a rotation drops the pending newline
	if err := a.step("write", func() error {
		n, err := a.write(a.live, line)
		a.size += int64(n)
		return err
	}); err != nil {
		// Part of the line may be in the file. If none is, this leaves a blank
		// line, which readers skip.
		a.newline = a.size > 0
		return err
	}
	a.newline = false
	a.postSyncDue = true
	return a.postSync()
}

func (a *Audit) framed(line []byte) []byte {
	if a.newline {
		return append([]byte{'\n'}, line...)
	}
	return line
}

// Close closes the live file and releases the lock. Later calls of Append
// fail.
func (a *Audit) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	var errs []error
	if a.live != nil {
		errs = append(errs, a.live.Close())
	}
	if a.lock != nil {
		errs = append(errs, a.lock.Close())
	}
	if a.dir != nil {
		errs = append(errs, a.dir.Close())
	}
	a.live, a.lock, a.dir = nil, nil, nil
	return errors.Join(errs...)
}

func (a *Audit) step(name string, do func() error) *StepError {
	if a.fault != nil {
		if err := a.fault(name); err != nil {
			return &StepError{name, err}
		}
	}
	if err := do(); err != nil {
		return &StepError{name, err}
	}
	return nil
}

// ready does every step that is due, in the ADR's order. After it the live
// file is open and may be written.
func (a *Audit) ready() *StepError {
	if a.dir == nil {
		if err := a.step("dir", a.openDir); err != nil {
			return err
		}
	}
	// Until this Shelf has the lock, it touches no other audit file.
	if a.lock == nil {
		if err := a.step("lock", a.takeLock); err != nil {
			// The operator may replace the folder to fix this, so the retry
			// opens it again.
			_ = a.dir.Close() // only read
			a.dir = nil
			return err
		}
	}
	if err := a.openLive(); err != nil {
		return err
	}
	if a.rotateDue || a.size >= a.limits.file {
		a.rotateDue = true
		if err := a.step("presync", a.live.Sync); err != nil {
			return err
		}
		if err := a.step("rename", a.rename); err != nil {
			return err
		}
		if err := a.openLive(); err != nil {
			return err
		}
	}
	if a.lastByteDue {
		if err := a.step("lastbyte", a.readLastByte); err != nil {
			return err
		}
	}
	if a.pruneDue {
		if err := a.step("prune", a.prune); err != nil {
			return err
		}
	}
	if a.postSyncDue {
		return a.postSync()
	}
	return nil
}

// openDir creates the audit folder if it is not there. It never creates the
// state directory: Shelf writes nothing directly in the config directory
// (Landlock ADR).
func (a *Audit) openDir() error {
	st, err := os.OpenRoot(a.stateDir)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }() // only read
	if err := st.Mkdir(auditDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := syncDir(st); err != nil {
		return err
	}
	a.dir, err = st.OpenRoot(auditDir)
	return err
}

func (a *Audit) takeLock() error {
	f, err := a.dir.OpenFile(auditLock, os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close() // nothing written
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return fmt.Errorf("another process holds the audit lock: %w", err)
		}
		return err
	}
	a.lock = f
	return nil
}

func (a *Audit) openLive() *StepError {
	if a.live == nil {
		flags := liveFlags
		if a.fresh {
			// Only this one try: a retry must not fail for ever on a file that
			// has appeared meanwhile, and appends to it.
			flags |= os.O_EXCL
			a.fresh = false
		}
		if err := a.step("open", func() error { return a.openFile(flags) }); err != nil {
			return err
		}
	}
	if a.dirSyncDue {
		if err := a.step("dirsync", func() error { return syncDir(a.dir) }); err != nil {
			return err
		}
		a.dirSyncDue = false
	}
	return nil
}

func (a *Audit) openFile(flags int) error {
	f, err := a.dir.OpenFile(auditLive, flags, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = errors.New(auditLive + " is not a regular file")
	}
	if err != nil {
		_ = f.Close() // nothing written
		return err
	}
	a.live, a.size, a.newline = f, fi.Size(), false
	a.lastByteDue = a.size > 0
	a.dirSyncDue, a.pruneDue = true, true
	return nil
}

// rename turns the synced live file into the rotated file with the next
// number. The caller opens a new one.
func (a *Audit) rename() error {
	files, err := a.rotated()
	if err != nil {
		return err
	}
	n := 1
	if len(files) > 0 {
		last := files[len(files)-1].n
		if last == math.MaxInt {
			return errors.New("no file number left after " + rotatedName(last))
		}
		n = last + 1
	}
	name := rotatedName(n)
	if _, err := a.dir.Lstat(name); err == nil {
		return errors.New(name + " exists")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := a.dir.Rename(auditLive, name); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// The live file was moved or deleted, so there is nothing left to
			// rotate. The next entry opens a new one.
			_ = a.live.Close() // synced already
			a.live, a.size, a.rotateDue, a.postSyncDue = nil, 0, false, false
		}
		return err
	}
	// The open file is now the rotated one, which never changes again.
	_ = a.live.Close() // synced already
	a.live, a.size = nil, 0
	a.newline, a.lastByteDue, a.postSyncDue = false, false, false
	a.rotateDue, a.fresh, a.dirSyncDue, a.pruneDue = false, true, true, true
	return nil
}

// readLastByte is the only read of an audit file.
func (a *Audit) readLastByte() error {
	f, err := a.dir.Open(auditLive)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // only read
	var b [1]byte
	if _, err := f.ReadAt(b[:], a.size-1); err != nil {
		return err
	}
	a.newline = b[0] != '\n'
	a.lastByteDue = false
	return nil
}

// prune deletes the rotated files with the lowest numbers, beyond the newest
// ones that are kept. It is the only delete in this package: it builds the
// name from a number, and goes through the audit folder's os.Root.
func (a *Audit) prune() error {
	files, err := a.rotated()
	if err != nil {
		return err
	}
	// Remove also deletes an empty directory, so other kinds of file never
	// count here.
	files = slices.DeleteFunc(files, func(f rotatedFile) bool { return !f.regular })
	for len(files) > a.limits.keep {
		name := rotatedName(files[0].n)
		if err := a.dir.Remove(name); err != nil {
			return err
		}
		a.log.Info("audit file deleted", "file", name)
		files = files[1:]
	}
	a.pruneDue = false
	return nil
}

func (a *Audit) postSync() *StepError {
	if err := a.step("postsync", a.live.Sync); err != nil {
		return err
	}
	a.postSyncDue = false
	return nil
}

type rotatedFile struct {
	n       int
	regular bool
}

// rotated lists what has a rotated file's name, lowest number first.
func (a *Audit) rotated() ([]rotatedFile, error) {
	d, err := a.dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }() // only read
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var out []rotatedFile
	for _, e := range entries {
		if n, ok := parseRotated(e.Name()); ok {
			out = append(out, rotatedFile{n, e.Type().IsRegular()})
		}
	}
	slices.SortFunc(out, func(x, y rotatedFile) int { return cmp.Compare(x.n, y.n) })
	return out, nil
}

func rotatedName(n int) string { return fmt.Sprintf("audit-%06d.jsonl", n) }

// parseRotated accepts only the exact names that rotatedName makes, so a
// number always leads back to the name that was listed.
func parseRotated(name string) (int, bool) {
	digits := strings.TrimSuffix(strings.TrimPrefix(name, "audit-"), ".jsonl")
	n, err := strconv.Atoi(digits)
	return n, err == nil && n > 0 && rotatedName(n) == name
}

func syncDir(r *os.Root) error {
	d, err := r.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
