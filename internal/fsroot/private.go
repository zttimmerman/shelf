package fsroot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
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

// openPrivate opens the directories that no folder may overlap. The state
// directory is left out if there is none, and so is the link target's if there
// is no config file. The caller closes what is returned, also after an error.
func openPrivate(configFile, stateDir string) ([]int, error) {
	var out []int
	open := func(dir string) error {
		fd, err := syscall.Open(dir, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		if err == nil {
			out = append(out, fd)
		}
		return err
	}

	if err := open(filepath.Dir(configFile)); err != nil {
		return out, fmt.Errorf("cannot open the config file's directory: %w", err)
	}
	target, err := filepath.EvalSymlinks(configFile)
	if err == nil {
		err = open(filepath.Dir(target))
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	} else {
		err = cause(err)
	}
	if err != nil {
		return out, fmt.Errorf("cannot open the directory of the config file's target: %w", err)
	}
	if err := open(stateDir); err != nil && !errors.Is(listError(err), ErrNotFound) {
		return out, fmt.Errorf("cannot open the state directory: %w", err)
	}
	return out, nil
}

func closeAll(fds []int) {
	for _, fd := range fds {
		_ = syscall.Close(fd) // nothing was written
	}
}

// overlaps reports whether root is, holds or sits inside one of the private
// directories. Both sides stay open meanwhile, so an ID cannot be reused.
func overlaps(root *os.Root, private []int) (bool, error) {
	d, err := root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return false, cause(err)
	}
	defer func() { _ = d.Close() }() // it was only read
	served, err := lineage(int(d.Fd()))
	if err != nil {
		return false, err
	}
	for _, fd := range private {
		kept, err := lineage(fd)
		if err != nil {
			return false, err
		}
		if slices.Contains(served, kept[0]) || slices.Contains(kept, served[0]) {
			return true, nil
		}
	}
	return false, nil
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
