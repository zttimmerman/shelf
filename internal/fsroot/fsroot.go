// Package fsroot is the only way Shelf reaches served folders (INV-01). Each
// named folder is one os.Root, opened at start and held, and Landlock is a
// second layer under them where the kernel has it. docs/routes.md gives the
// path and link rules.
//
// No error of this package holds a path, so each one is safe to log (INV-14).
package fsroot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrNotFound is what List and Search answer for a path that is not a directory
// inside the folder, whatever the reason: it is a bad path, it is missing, it
// is a file, or a link in it leads out (threats I1, I5).
var ErrNotFound = errors.New("not found")

// Folder is a folder to open.
type Folder struct {
	Name     string
	Path     string // where it is on the server
	Writable bool   // Landlock lets Shelf change what is in it
}

// Problem is why a folder cannot be served.
type Problem struct {
	Folder  int // its index, or -1 if the problem is not about one folder
	Message string
}

// Roots are the open folders. Its methods may be called from several
// goroutines.
type Roots struct {
	folders []folder
}

type folder struct {
	Folder
	root *os.Root
	at   place
}

// mountTable lists the mounts that this process sees.
const mountTable = "/proc/self/mountinfo"

// Open opens every folder and holds it. It refuses one that is, holds or sits
// inside a private directory: the one configFile is in, the one its target is
// in if it is a link, or stateDir if there is one. It also refuses one that
// holds configFile's source, if that file is a mount of its own. On any problem
// nothing stays open. It needs /proc, and refuses every folder without it.
//
// It compares where the opened directories are in the directory tree, so it
// sees through links, and where they are on their filesystems, so it sees
// through mounts (place). It cannot see two views of one disk (on Unraid,
// /mnt/cache or /mnt/diskN against /mnt/user), a mount deeper inside a folder
// that shows something private, or that a directory below a private one, other
// than stateDir, is a mount from elsewhere (docs/install.md).
func Open(configFile, stateDir string, folders []Folder) (*Roots, []Problem) {
	return openWith(mountTable, configFile, stateDir, folders)
}

// openWith is Open with the name of the mount table, for tests.
func openWith(mountTable, configFile, stateDir string, folders []Folder) (*Roots, []Problem) {
	kept, err := openPrivate(configFile, stateDir)
	defer kept.close()
	if err != nil {
		return nil, []Problem{{-1, err.Error()}}
	}

	r := &Roots{}
	var problems []Problem
	var opened []int // the index of each of r.folders in folders
	for i, f := range folders {
		// The slash makes the kernel refuse anything but a directory. Without
		// it, opening a FIFO would wait for a writer.
		root, err := os.OpenRoot(f.Path + "/")
		if err != nil {
			problems = append(problems, Problem{i, "cannot open the directory: " + cause(err).Error()})
			continue
		}
		r.folders = append(r.folders, folder{Folder: f, root: root})
		opened = append(opened, i)
	}
	// Only now, because opening a directory can mount it. Everything stays open
	// while it is compared, so no inode number can be used again.
	problems = append(problems, r.locate(mountTable, kept, opened)...)
	if len(problems) > 0 {
		_ = r.Close() // nothing was served
		slices.SortFunc(problems, func(a, b Problem) int { return a.Folder - b.Folder })
		return nil, problems
	}
	return r, nil
}

// locate works out where each open folder is, and returns a problem for each
// one that exposes something private or that it cannot check. opened has the
// folders' indexes for the problems.
func (r *Roots) locate(mountTable string, kept private, opened []int) []Problem {
	mounts, err := readProc(mountTable)
	if err != nil {
		return []Problem{{-1, "cannot check where the config file or the state directory is mounted from: " + cause(err).Error()}}
	}
	secret, err := kept.places(mounts)
	if err != nil {
		return []Problem{{-1, "cannot check where the config file or the state directory is mounted from: " + err.Error()}}
	}
	var problems []Problem
	for n := range r.folders {
		f := &r.folders[n]
		f.at, err = placeOfRoot(f.root, mounts)
		switch {
		case err != nil:
			problems = append(problems, Problem{opened[n], "cannot compare the directory with the config file's: " + err.Error()})
		case secret.exposedBy(f.at):
			problems = append(problems, Problem{opened[n], "the directory, once links and mounts are followed, must not contain, be or sit inside the config file's directory"})
		}
	}
	return problems
}

// Close closes every folder.
func (r *Roots) Close() error {
	var errs []error
	for _, f := range r.folders {
		errs = append(errs, f.root.Close())
	}
	return errors.Join(errs...)
}

// Kind is what an entry is.
type Kind string

// The kinds. A link that leads to something inside the folder has its target's
// kind; Link is one that does not, that os.Root refuses, or whose target cannot
// be read.
const (
	Dir     Kind = "folder"
	File    Kind = "file"
	Link    Kind = "link"
	Other   Kind = "other"   // a socket, a FIFO or a device
	Unknown Kind = "unknown" // it cannot be read, so only its name is known
)

// Entry is one entry of a directory.
type Entry struct {
	Name    string // as on disk: it may be invalid UTF-8 or hold a backslash
	Kind    Kind
	Size    int64     // of a file, or 0
	ModTime time.Time // zero for a Link or an Unknown
}

// Listing is what List read of a directory.
type Listing struct {
	Entries []Entry // in no particular order
	Limited bool    // the directory holds more than the limit

	// Unreadable counts the Unknown entries, and the links whose target could
	// not be read. Cause is the first one's error, or nil.
	Unreadable int
	Cause      error
}

func (l *Listing) unreadable(err error) {
	l.Unreadable++
	if l.Cause == nil {
		l.Cause = err
	}
}

// readBatch is how many entries List and Search read before they look at their
// context again.
const readBatch = 128

// List reads one directory in the named folder. p is a ValidPath. It stops at
// limit entries, which must be at least 1. An entry that cannot be read does
// not end the listing. If ctx ends first, List returns what it has read with
// ctx's error. Any other error is about p itself, and is ErrNotFound or a fault
// on the server.
func (r *Roots) List(ctx context.Context, name, p string, limit int) (Listing, error) {
	root, err := r.at(name, p)
	if err != nil {
		return Listing{}, err
	}
	return list(ctx, root, p, limit)
}

// at returns the named folder's root, or ErrNotFound if there is none or p is
// not a ValidPath.
func (r *Roots) at(name, p string) (*os.Root, error) {
	if ValidPath(p) {
		for _, f := range r.folders {
			if f.Name == name {
				return f.root, nil
			}
		}
	}
	return nil, ErrNotFound
}

func list(ctx context.Context, root *os.Root, p string, limit int) (Listing, error) {
	d, err := root.OpenFile(p, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return Listing{}, listError(err)
	}
	defer func() { _ = d.Close() }() // it was only read
	var l Listing
	for {
		if err := ctx.Err(); err != nil {
			return l, err
		}
		// A directory opened through a root stats its entries relative to its
		// own descriptor, so nothing swapped in at its path meanwhile is read.
		// It leaves out an entry that is gone by then. One entry past the limit
		// tells whether there are more.
		read, err := d.ReadDir(min(readBatch, limit+1-len(l.Entries)))
		for _, e := range read {
			if len(l.Entries) == limit {
				l.Limited = true
				return l, nil
			}
			info, err := e.Info()
			if err != nil {
				return Listing{}, listError(err)
			}
			if info.Mode().Type() == fs.ModeSymlink {
				if err := ctx.Err(); err != nil { // a batch of slow targets adds up
					return l, err
				}
				// Through the folder's root, which allows a link to elsewhere in
				// the folder and refuses one that leaves it.
				info, err = root.Stat(path.Join(p, e.Name()))
				if err != nil {
					if err := listError(err); err != ErrNotFound {
						l.unreadable(err)
					}
					l.Entries = append(l.Entries, Entry{Name: e.Name(), Kind: Link})
					continue
				}
			}
			l.Entries = append(l.Entries, entry(e.Name(), info))
		}
		if errors.Is(err, io.EOF) {
			return l, nil
		}
		if name, ok := failedEntry(d, err); ok {
			if len(l.Entries) == limit {
				l.Limited = true
				return l, nil
			}
			l.unreadable(cause(err))
			l.Entries = append(l.Entries, Entry{Name: name, Kind: Unknown})
			continue
		}
		if err != nil {
			return Listing{}, listError(err)
		}
	}
}

// failedEntry returns the name of the entry of d that ReadDir could not stat,
// if that is what err is about. ReadDir has then returned the entries before
// it, and the next call goes on after it. Package os does not document this:
// TestUnreadableEntry fails if it changes.
func failedEntry(d *os.File, err error) (string, bool) {
	pe, ok := errors.AsType[*fs.PathError](err)
	if !ok || pe.Op != "fstatat" {
		return "", false
	}
	name, ok := strings.CutPrefix(pe.Path, d.Name()+"/")
	return name, ok && name != "" && !strings.Contains(name, "/")
}

func entry(name string, info fs.FileInfo) Entry {
	e := Entry{Name: name, Kind: kind(info.Mode()), ModTime: info.ModTime()}
	if e.Kind == File {
		e.Size = info.Size()
	}
	return e
}

// kind is the kind of anything but a link.
func kind(m fs.FileMode) Kind {
	switch {
	case m.IsDir():
		return Dir
	case m.IsRegular():
		return File
	}
	return Other
}

// listError sorts an error into ErrNotFound or a fault.
func listError(err error) error {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		if errors.Is(err, fs.ErrClosed) {
			return cause(err)
		}
		return ErrNotFound // os.Root's refusal to leave the folder is the only error with no errno
	}
	switch errno {
	case syscall.ENOENT, syscall.ENOTDIR, syscall.ELOOP, syscall.ENAMETOOLONG:
		return ErrNotFound
	}
	return cause(err)
}

// cause is err without the path it is about.
func cause(err error) error {
	op, inner := "unknown", err
	for {
		pe, ok := errors.AsType[*fs.PathError](inner)
		if !ok {
			break
		}
		op, inner = pe.Op, pe.Err
	}
	return fmt.Errorf("%s: %w", op, inner)
}
