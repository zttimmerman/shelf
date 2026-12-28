// Package fsroot is the only way Shelf reaches served folders (INV-01). Each
// named folder is one os.Root, opened at start and held, and Landlock is a
// second layer under them where the kernel has it. docs/routes.md gives the
// path and link rules.
//
// No error of this package holds a path, so each one is safe to log (INV-14).
package fsroot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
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
}

// Open opens every folder and holds it. It refuses one that is, holds or sits
// inside a private directory: the one configFile is in, the one its target is
// in if it is a link, or stateDir if there is one. On any problem nothing stays
// open.
//
// It compares the opened directories by device and inode, so it sees through
// links, and through a second mount of a private directory itself from the same
// filesystem. It cannot see a mount from another view of the disk (on Unraid,
// /mnt/cache or /mnt/diskN against /mnt/user), of a directory above a private
// one, or of one below it, such as /config/tailscale (docs/install.md).
func Open(configFile, stateDir string, folders []Folder) (*Roots, []Problem) {
	private, err := openPrivate(configFile, stateDir)
	defer closeAll(private)
	if err != nil {
		return nil, []Problem{{-1, err.Error()}}
	}

	r := &Roots{}
	var problems []Problem
	for i, f := range folders {
		// The slash makes the kernel refuse anything but a directory. Without
		// it, opening a FIFO would wait for a writer.
		root, err := os.OpenRoot(f.Path + "/")
		if err != nil {
			problems = append(problems, Problem{i, "cannot open the directory: " + cause(err).Error()})
			continue
		}
		r.folders = append(r.folders, folder{f, root})
		overlap, err := overlaps(root, private)
		switch {
		case err != nil:
			problems = append(problems, Problem{i, "cannot compare the directory with the config file's: " + err.Error()})
		case overlap:
			problems = append(problems, Problem{i, "the directory, once links and mounts are followed, must not contain, be or sit inside the config file's directory"})
		}
	}
	if len(problems) > 0 {
		_ = r.Close() // nothing was served
		return nil, problems
	}
	return r, nil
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
// kind; Link is one that does not, or that os.Root refuses.
const (
	Dir   Kind = "folder"
	File  Kind = "file"
	Link  Kind = "link"
	Other Kind = "other" // a socket, a FIFO or a device
)

// Entry is one entry of a directory.
type Entry struct {
	Name    string // as on disk: it may be invalid UTF-8 or hold a backslash
	Kind    Kind
	Size    int64     // of a file, or 0
	ModTime time.Time // zero for a Link
}

// List returns the entries of one directory in the named folder, in no
// particular order. p is a ValidPath. Any error but ErrNotFound is a fault on
// the server.
func (r *Roots) List(name, p string) ([]Entry, error) {
	root, err := r.at(name, p)
	if err != nil {
		return nil, err
	}
	return list(root, p)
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

func list(root *os.Root, p string) ([]Entry, error) {
	d, err := root.OpenFile(p, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, listError(err)
	}
	defer func() { _ = d.Close() }() // it was only read
	// A directory opened through a root stats its entries relative to its own
	// descriptor, so nothing swapped in at its path meanwhile is read.
	read, err := d.ReadDir(-1)
	if err != nil {
		return nil, listError(err)
	}
	out := make([]Entry, 0, len(read))
	for _, e := range read {
		info, err := e.Info()
		if err != nil {
			return nil, listError(err)
		}
		if info.Mode().Type() == fs.ModeSymlink {
			// Through the folder's root, which allows a link to elsewhere in
			// the folder and refuses one that leaves it.
			info, err = root.Stat(path.Join(p, e.Name()))
			if err != nil {
				out = append(out, Entry{Name: e.Name(), Kind: Link})
				continue
			}
		}
		out = append(out, entry(e.Name(), info))
	}
	return out, nil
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
