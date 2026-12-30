package fsroot

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
	"time"
)

// Contents are an open regular file inside a folder. Their errors hold no path.
type Contents struct {
	io.ReadSeekCloser
	Size    int64     // when it was opened
	ModTime time.Time // then too
}

// Open opens a file in the named folder for reading. p is a ValidPath. Anything
// but a regular file inside the folder is ErrNotFound; any other error is a
// fault on the server.
//
// It looks at the type before it opens, because opening is not harmless: a FIFO
// lets a waiting writer go on, and a device runs its driver. That look decides
// nothing for good. The open never waits, as a plain one of a FIFO would, and
// what it opened is checked again, so nothing swapped in meanwhile gets through
// (threat T2).
func (r *Roots) Open(name, p string) (*Contents, error) {
	root, err := r.at(name, p)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(p)
	if err != nil {
		return nil, openError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, ErrNotFound
	}
	f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, openError(err)
	}
	info, err = f.Stat()
	if err != nil {
		_ = f.Close() // nothing was read
		return nil, openError(err)
	}
	if !info.Mode().IsRegular() {
		_ = f.Close() // nothing was read
		return nil, ErrNotFound
	}
	return &Contents{ReadSeekCloser: pathless{f}, Size: info.Size(), ModTime: info.ModTime()}, nil
}

// openError is listError for a path that may change meanwhile: ENXIO is a socket
// that took the file's place, and ESTALE, on Unraid's /mnt/user, a file that was
// replaced.
func openError(err error) error {
	if errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.ESTALE) {
		return ErrNotFound
	}
	return listError(err)
}

// pathless is a file whose errors do not name it.
type pathless struct{ f *os.File }

func (p pathless) Read(b []byte) (int, error) {
	n, err := p.f.Read(b)
	return n, withoutPath(err)
}

func (p pathless) Seek(offset int64, whence int) (int64, error) {
	n, err := p.f.Seek(offset, whence)
	return n, withoutPath(err)
}

func (p pathless) Close() error { return withoutPath(p.f.Close()) }

func withoutPath(err error) error {
	if _, ok := errors.AsType[*fs.PathError](err); ok {
		return cause(err)
	}
	return err // nil or io.EOF
}
