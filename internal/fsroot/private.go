package fsroot

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"syscall"
)

// oPath is O_PATH, which package syscall lacks: a descriptor that names a file
// and cannot read it. It needs no permission on the file itself.
const oPath = 0x200000

// maxDepth bounds a walk up to /, which never ends on a detached mount.
const maxDepth = 4096

// dirID tells one directory from another, whatever path it was reached by.
type dirID struct{ dev, ino uint64 }

// private holds descriptors of what no folder may expose. The caller closes it.
type private struct {
	dirs []int // the directories that no folder may overlap
	file []int // the config file, if there is one
}

// openPrivate opens the config file's directory, its link target's, the state
// directory and the config file. The state directory is left out if there is
// none, and so are the target's and the file if there is no config file. What
// it returns must be closed also after an error.
func openPrivate(configFile, stateDir string) (private, error) {
	var p private
	open := func(dir string) error {
		fd, err := syscall.Open(dir, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		if err == nil {
			p.dirs = append(p.dirs, fd)
		}
		return err
	}

	if err := open(filepath.Dir(configFile)); err != nil {
		return p, fmt.Errorf("cannot open the config file's directory: %w", err)
	}
	target, err := filepath.EvalSymlinks(configFile)
	switch {
	case err == nil:
		if err := open(filepath.Dir(target)); err != nil {
			return p, fmt.Errorf("cannot open the directory of the config file's target: %w", err)
		}
		fd, err := syscall.Open(target, oPath|syscall.O_CLOEXEC, 0)
		if err != nil {
			return p, fmt.Errorf("cannot open the config file: %w", err)
		}
		p.file = append(p.file, fd)
	case !errors.Is(err, fs.ErrNotExist):
		return p, fmt.Errorf("cannot open the directory of the config file's target: %w", cause(err))
	}
	if err := open(stateDir); err != nil && !errors.Is(listError(err), ErrNotFound) {
		return p, fmt.Errorf("cannot open the state directory: %w", err)
	}
	return p, nil
}

func (p private) close() {
	for _, fd := range slices.Concat(p.dirs, p.file) {
		_ = syscall.Close(fd) // nothing was written
	}
}

// places works out where everything in p is.
func (p private) places(mounts string) (privatePlaces, error) {
	var out privatePlaces
	for _, fd := range p.dirs {
		at, err := placeOf(fd, mounts)
		if err != nil {
			return privatePlaces{}, err
		}
		out.dirs = append(out.dirs, at)
	}
	for _, fd := range p.file {
		at, err := sourceOf(fd, mounts)
		if err != nil {
			return privatePlaces{}, err
		}
		out.file = append(out.file, at)
	}
	return out, nil
}

// privatePlaces is where a private is.
type privatePlaces struct {
	dirs []place
	file []source
}

// exposedBy reports whether folder is, holds or sits inside one of the private
// directories, or holds the config file. The file can be a mount of its own,
// from a directory that is not private: a folder beside it there is fine.
func (p privatePlaces) exposedBy(folder place) bool {
	return slices.ContainsFunc(p.dirs, func(dir place) bool {
		return folder.inside(dir) || dir.inside(folder)
	}) || slices.ContainsFunc(p.file, func(file source) bool {
		return file.within(folder.source)
	})
}

// lineage returns the ID of an open directory, then of each one above it, up
// to /. It walks by descriptor, so it sees where the directory really is.
func lineage(fd int) ([]dirID, error) {
	top, err := syscall.Open("/", oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Close(top) }()
	topID, err := idOf(top)
	if err != nil {
		return nil, err
	}
	id, err := idOf(fd)
	if err != nil {
		return nil, err
	}
	out := []dirID{id}
	cur := -1 // the caller owns fd
	defer func() {
		if cur >= 0 {
			_ = syscall.Close(cur)
		}
	}()
	for range maxDepth {
		up, err := syscall.Openat(fd, "..", oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		if cur >= 0 {
			_ = syscall.Close(cur)
		}
		fd, cur = up, up
		upID, err := idOf(up)
		if err != nil {
			return nil, err
		}
		if upID == id && id == topID {
			return out, nil // only / is its own parent
		}
		id = upID
		out = append(out, id)
	}
	return nil, errors.New("cannot find the way up to /")
}

func idOf(fd int) (dirID, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return dirID{}, err
	}
	return dirID{st.Dev, st.Ino}, nil
}
