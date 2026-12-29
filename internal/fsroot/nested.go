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
// mount of its own. It cannot see what Open cannot.
func (r *Roots) Nested() []Nesting {
	var out []Nesting
	for o, outer := range r.folders {
		for i, inner := range r.folders {
			if o != i && inner.at.inside(outer.at) {
				out = append(out, Nesting{o, i})
			}
		}
	}
	return out
}

// place is where a directory is.
type place struct {
	up []dirID // itself, then each directory above it
	source
}

// source is where a directory or file is on its filesystem, whatever it is mounted as.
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

// placeOfRoot is placeOf for an open root.
func placeOfRoot(root *os.Root, mounts string) (place, error) {
	d, err := root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return place{}, cause(err)
	}
	defer func() { _ = d.Close() }() // it was only read
	return placeOf(int(d.Fd()), mounts)
}

// placeOf works out where an open directory is. mounts is the mount table, read
// after the directory was opened.
func placeOf(fd int, mounts string) (place, error) {
	up, err := lineage(fd)
	if err != nil {
		return place{}, err
	}
	src, err := sourceOf(fd, mounts)
	return place{up, src}, err
}

// sourceOf works out the source of an open directory or file.
func sourceOf(fd int, mounts string) (source, error) {
	n := strconv.Itoa(fd)
	at, err := os.Readlink("/proc/self/fd/" + n)
	if err != nil {
		return source{}, cause(err)
	}
	info, err := readProc("/proc/self/fdinfo/" + n)
	if err != nil {
		return source{}, cause(err)
	}
	src, ok := findSource(mounts, mountID(info), at)
	if !ok {
		return source{}, errors.New("its mount is not in the mount table")
	}
	return src, nil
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

// findSource works out the source of the directory or file at the path at, on the
// mount with the given ID. mounts is /proc/self/mountinfo (proc(5)): each line
// has the mount's ID, its parent's, the device, the mount's root on the
// filesystem and the mount point.
func findSource(mounts, id, at string) (source, bool) {
	for line := range strings.Lines(mounts) {
		f := strings.Split(line, " ") // not Fields: names can hold other Unicode spaces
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
