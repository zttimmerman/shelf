package fsroot

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"syscall"
)

// Match is an entry that a search found.
type Match struct {
	Dir  string // the directory it is in, inside the folder; "." is the top
	Name string // as on disk: it may be invalid UTF-8 or hold a backslash
	Kind Kind   // never Link or Unknown
}

// Found is what a search found.
type Found struct {
	Matches []Match // in no particular order
	Limited bool    // the search stopped at its limit, so there may be more

	// Unreadable counts the directories that could not be read, or not to the
	// end, and the links that match but whose target could not be read. Cause is
	// the first one's error, or nil.
	Unreadable int
	Cause      error
}

// Search looks for entries whose name match accepts, in the directory p of the
// named folder and in everything below it. p is a ValidPath. It stops at limit
// matches. If ctx ends first, it returns what it has found with ctx's error.
// Any other error is about p itself, and is one that List would give.
//
// It goes breadth first, so what is near the start is found first. It never
// goes down through a link. A link that matches is found with its target's
// kind, or not at all if List would call it a Link. If its target cannot be
// read, it is counted in Unreadable.
func (r *Roots) Search(ctx context.Context, name, p string, limit int, match func(name string) bool) (Found, error) {
	root, err := r.at(name, p)
	if err != nil {
		return Found{}, err
	}
	s := search{root: root, limit: limit, match: match, queue: []string{p}}
	for len(s.queue) > 0 && !s.found.Limited {
		dir := s.queue[0]
		s.queue = s.queue[1:]
		err := s.read(ctx, dir)
		switch {
		case err == nil:
		case err == ctx.Err():
			return s.found, err
		case dir == p:
			return Found{}, err
		case errors.Is(err, ErrNotFound): // it went away, or a link out took its place
		default:
			s.found.unreadable(err)
		}
	}
	return s.found, nil
}

func (f *Found) unreadable(err error) {
	f.Unreadable++
	if f.Cause == nil {
		f.Cause = err
	}
}

type search struct {
	root  *os.Root
	limit int
	match func(string) bool
	queue []string // the directories still to read
	found Found
}

// read looks at the entries of one directory, and queues its subdirectories.
func (s *search) read(ctx context.Context, dir string) error {
	d, err := openNames(s.root, dir)
	if err != nil {
		return listError(err)
	}
	defer func() { _ = d.Close() }() // it was only read
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := d.ReadDir(readBatch)
		for _, e := range entries {
			if e.IsDir() { // false for a link to one
				s.queue = append(s.queue, path.Join(dir, e.Name()))
			}
			if !s.match(e.Name()) {
				continue
			}
			mode := e.Type()
			if mode == fs.ModeSymlink {
				// Through the folder's root, which refuses a link that leaves it.
				info, err := s.root.Stat(path.Join(dir, e.Name()))
				if err != nil {
					if err := listError(err); err != ErrNotFound {
						s.found.unreadable(err)
					}
					continue
				}
				mode = info.Mode()
			}
			s.found.Matches = append(s.found.Matches, Match{Dir: dir, Name: e.Name(), Kind: kind(mode)})
			if len(s.found.Matches) >= s.limit {
				s.found.Limited = true
				return nil
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return listError(err)
		}
	}
}

// openNames opens a directory through root, to read the names and types in it.
//
// ReadDir on a file that came from an os.Root also stats every entry. Over a
// large tree that is most of the time (about 60% on Unraid's /mnt/user), and
// one entry that cannot be read hides the ones after it. So this returns a
// plain file on the same open directory. ReadDir on that takes the types from
// the directory itself, or if the filesystem gives none, stats the entry
// relative to the descriptor. Do not call Info on its entries: that goes by
// path, outside root.
func openNames(root *os.Root, dir string) (*os.File, error) {
	d, err := root.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }() // it was only read
	fd, err := syscall.Dup(int(d.Fd()))
	if err != nil {
		return nil, &fs.PathError{Op: "dup", Path: dir, Err: err}
	}
	return os.NewFile(uintptr(fd), "directory"), nil
}
