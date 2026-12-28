package fsroot

import (
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Nesting is a folder that is another one, or sits inside it. Both are indexes
// into the folders given to Open.
type Nesting struct{ Outer, Inner int }

// Nested returns every pair of folders of which one can be reached through the
// other. Two names for one directory give a pair each way.
//
// It looks at where each folder is in the directory tree, and at where its
// mount is on the filesystem, because a container usually gets each folder as a
// mount of its own. It cannot see two views of one disk (on Unraid, /mnt/cache
// or /mnt/diskN against /mnt/user), nor a mount elsewhere inside a folder that
// shows another one.
func (r *Roots) Nested() ([]Nesting, error) {
	mounts, err := readProc("/proc/self/mountinfo")
	if err != nil {
		return nil, cause(err)
	}
	places := make([]place, len(r.folders))
	for i, f := range r.folders {
		if places[i], err = placeOf(f.root, mounts); err != nil {
			return nil, err
		}
	}
	var out []Nesting
	for o, outer := range places {
		for i, inner := range places {
			if o != i && inner.inside(outer) {
				out = append(out, Nesting{o, i})
			}
		}
	}
	return out, nil
}

// place is where a directory is.
type place struct {
	up []dirID // itself, then each directory above it
	source
}

// source is where a directory is on its filesystem, whatever it is mounted as.
type source struct{ dev, path string }

func (p place) inside(outer place) bool {
	return slices.Contains(p.up, outer.up[0]) || p.within(outer.source)
}

func (s source) within(outer source) bool {
	_, ok := below(s.path, outer.path)
	return ok && s.dev == outer.dev
}

// below returns the rest of p after dir, if p is dir or under it. Both are
// clean and absolute.
func below(p, dir string) (string, bool) {
	if p == dir || dir == "/" {
		return p[len(dir):], true
	}
	rest, ok := strings.CutPrefix(p, dir+"/")
	return rest, ok
}

func placeOf(root *os.Root, mounts string) (place, error) {
	d, err := root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return place{}, cause(err)
	}
	defer func() { _ = d.Close() }() // it was only read
	fd := strconv.Itoa(int(d.Fd()))
	up, err := lineage(int(d.Fd()))
	if err != nil {
		return place{}, err
	}
	at, err := os.Readlink("/proc/self/fd/" + fd)
	if err != nil {
		return place{}, cause(err)
	}
	info, err := readProc("/proc/self/fdinfo/" + fd)
	if err != nil {
		return place{}, cause(err)
	}
	src, ok := findSource(mounts, mountID(info), at)
	if !ok {
		return place{}, errors.New("a folder's mount is not in the mount table")
	}
	return place{up, src}, nil
}

// mountID is the mnt_id in a /proc/self/fdinfo file, or "".
func mountID(info string) string {
	for line := range strings.Lines(info) {
		if id, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			return strings.TrimSpace(id)
		}
	}
	return ""
}

// findSource works out the source of the directory at the path at, on the
// mount with the given ID. mounts is /proc/self/mountinfo (proc(5)): each line
// has the mount's ID, its parent's, the device, the mount's root on the
// filesystem and the mount point.
func findSource(mounts, id, at string) (source, bool) {
	for line := range strings.Lines(mounts) {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != id {
			continue
		}
		rest, ok := below(at, unescape.Replace(f[4]))
		return source{f[2], path.Join(unescape.Replace(f[3]), rest)}, ok
	}
	return source{}, false
}

// unescape undoes the kernel's escapes in mountinfo.
var unescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func readProc(name string) (string, error) {
	f, err := os.OpenFile(name, os.O_RDONLY, 0) // #nosec G304 -- a fixed name in /proc
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // it was only read
	b, err := io.ReadAll(f)
	return string(b), err
}
