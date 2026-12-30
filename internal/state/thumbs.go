package state

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	thumbsDir = "thumbs"
	tempEnd   = ".tmp" // the end of the name of an entry that is being written

	// thumbsLimit is the most the cache takes on the disk: 512 MB.
	thumbsLimit = 512_000_000
	// thumbBlock is what the disk gives out at once. An entry counts as whole
	// blocks, so that a million remembered failures cannot fill it either.
	thumbBlock = 4096
	// maxThumb is the largest entry that is read. A real one is far smaller.
	maxThumb = 4_000_000
)

// The kinds of entry. A file of zeros, as a power loss can leave, is neither.
const (
	kindThumb   = 1
	kindFailure = 2
)

// Thumbs is the thumbnail cache: one file for each entry in stateDir/thumbs,
// named by its key, which is a hash that the caller makes: no path can reach this
// package (INV-01). A file holds its kind, the thumbnail and a CRC-32 of both.
// When it is full, the entries made first go first.
type Thumbs struct {
	stateDir string
	log      *slog.Logger
	limit    int64

	mu    sync.Mutex
	dir   *os.Root // nil until it is needed, and after it has gone
	off   bool     // the last write failed
	known bool     // order and total are what is in the folder
	order []thumb  // the oldest first
	total int64
}

type thumb struct {
	key  [32]byte
	size int64 // as it counts toward the limit
}

// NewThumbs returns the cache in stateDir/thumbs. It touches no file yet, and
// makes that folder with the first entry.
func NewThumbs(stateDir string, log *slog.Logger) *Thumbs {
	return &Thumbs{stateDir: stateDir, log: log, limit: thumbsLimit}
}

// Get returns the thumbnail under a key. If it is remembered that there is none,
// that is nil and true. An entry that is missing, damaged or unreadable is false.
func (t *Thumbs) Get(key [32]byte) ([]byte, bool) {
	t.mu.Lock()
	if t.dir == nil {
		t.dir, _ = openThumbs(t.stateDir, false) // if it is not there, neither is the entry
	}
	dir := t.dir
	t.mu.Unlock()
	if dir == nil {
		return nil, false
	}
	f, err := dir.Open(name(key))
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }() // only read
	b, err := io.ReadAll(io.LimitReader(f, maxThumb+1))
	if err != nil || len(b) > maxThumb || len(b) < 1+crc32.Size {
		return nil, false
	}
	body, sum := b[:len(b)-crc32.Size], b[len(b)-crc32.Size:]
	if crc32.ChecksumIEEE(body) != binary.BigEndian.Uint32(sum) {
		return nil, false
	}
	switch {
	case body[0] == kindThumb && len(body) > 1:
		return body[1:], true
	case body[0] == kindFailure && len(body) == 1:
		return nil, true
	}
	return nil, false
}

// Put keeps a thumbnail, or with nil that there is none. If it cannot, it logs
// that once, until a write works again: the cache only saves work.
func (t *Thumbs) Put(key [32]byte, data []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	err := t.put(key, data)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESTALE) {
		// Someone deleted the folder. This makes a new one.
		t.forget()
		err = t.put(key, data)
	}
	switch {
	case err != nil && !t.off:
		t.log.Warn("thumbnail cache cannot be written, thumbnails are made each time", "error", bare(err).Error())
	case err == nil && t.off:
		t.log.Info("thumbnail cache can be written again")
	}
	t.off = err != nil
}

func (t *Thumbs) put(key [32]byte, data []byte) error {
	if t.dir == nil || !t.known {
		if err := t.load(); err != nil {
			return err
		}
	}
	b := []byte{kindFailure}
	if data != nil {
		b = append([]byte{kindThumb}, data...)
	}
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b))

	size := onDisk(int64(len(b)))
	for len(t.order) > 0 && t.total+size > t.limit {
		if err := t.dir.Remove(name(t.order[0].key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		t.total -= t.order[0].size
		t.order = t.order[1:]
	}

	// No sync: after a power loss an entry may be cut short, and then its CRC is
	// wrong and it is made again.
	temp := name(key) + tempEnd
	err := t.dir.WriteFile(temp, b, 0o600)
	if err == nil {
		err = t.dir.Rename(temp, name(key))
	}
	if err != nil {
		_ = t.dir.Remove(temp) // the next start tries again
		return err
	}
	// It may take the place of a damaged one.
	t.order = slices.DeleteFunc(t.order, func(x thumb) bool {
		if x.key == key {
			t.total -= x.size
		}
		return x.key == key
	})
	t.order = append(t.order, thumb{key, size})
	t.total += size
	return nil
}

// load opens the folder, and makes it if need be. It reads what is in it, and
// deletes what an interrupted write left. Anything else there stays.
func (t *Thumbs) load() error {
	t.forget()
	dir, err := openThumbs(t.stateDir, true)
	if err != nil {
		return err
	}
	t.dir = dir
	d, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }() // only read
	files, err := d.ReadDir(-1)
	if err != nil {
		return err
	}
	type made struct {
		thumb
		at time.Time
	}
	var found []made
	for _, f := range files {
		base, temp := strings.CutSuffix(f.Name(), tempEnd)
		key, ok := parseName(base)
		if !ok || !f.Type().IsRegular() {
			continue
		}
		if temp {
			if err := dir.Remove(f.Name()); err != nil {
				return err
			}
			continue
		}
		info, err := dir.Lstat(f.Name())
		if err != nil {
			return err
		}
		found = append(found, made{thumb{key, onDisk(info.Size())}, info.ModTime()})
	}
	slices.SortFunc(found, func(a, b made) int {
		return cmp.Or(a.at.Compare(b.at), slices.Compare(a.key[:], b.key[:]))
	})
	for _, f := range found {
		t.order = append(t.order, f.thumb)
		t.total += f.size
	}
	t.known = true
	return nil
}

// forget closes the folder. The next write reads it again.
func (t *Thumbs) forget() {
	if t.dir != nil {
		_ = t.dir.Close() // each file in it is closed already
	}
	t.dir, t.known, t.order, t.total = nil, false, nil, 0
}

// Close closes the folder.
func (t *Thumbs) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.forget()
}

// openThumbs never makes the state directory, as for the audit log.
func openThumbs(stateDir string, create bool) (*os.Root, error) {
	st, err := os.OpenRoot(stateDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }() // only read
	if create {
		if err := st.Mkdir(thumbsDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	return st.OpenRoot(thumbsDir)
}

// onDisk is what a file of n bytes counts as: whole blocks, and at least one.
func onDisk(n int64) int64 { return max(1, (n+thumbBlock-1)/thumbBlock) * thumbBlock }

func name(key [32]byte) string { return hex.EncodeToString(key[:]) }

// parseName accepts only the exact names that name makes.
func parseName(s string) ([32]byte, bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != sha256.Size || name([32]byte(b)) != s {
		return [32]byte{}, false
	}
	return [32]byte(b), true
}

// bare is a file error without the file's name.
func bare(err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return e.Err
	}
	if e, ok := errors.AsType[*os.LinkError](err); ok {
		return e.Err
	}
	return err
}
