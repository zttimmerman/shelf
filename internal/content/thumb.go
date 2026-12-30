package content

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/media"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/viewlink"
)

// Thumbs keeps thumbnails. *state.Thumbs is the real one.
type Thumbs interface {
	// The key is thumbKey's. Get returns what Put kept: with nil and true, that there is none.
	Get([32]byte) ([]byte, bool)
	Put([32]byte, []byte)
}

// thumbFormat is part of every key. A new number makes every thumbnail again,
// and tries the files again that had none: change it with the limits or the
// output of media.Thumbnail, and with a Go version whose decoders refuse other
// files than before.
const thumbFormat = 1

// thumb sends a thumbnail of the link's file. A file that has none gets the same
// 404 as a bad link.
func (l listener) thumb(w http.ResponseWriter, r *http.Request) {
	target, _ := r.Context().Value(targetKey{}).(viewlink.Target)
	// The file is opened before anything else, also for a thumbnail that is in
	// the cache: whoever cannot have the file cannot have that either (threat I1).
	f, err := l.Files.Open(target.Folder, target.Path)
	if err != nil {
		if !errors.Is(err, fsroot.ErrNotFound) {
			l.fault(r, err)
		}
		notFound(w, r)
		return
	}
	defer func() { _ = f.Close() }() // it was only read

	if !media.TypeOf(target.Path).Thumbnail {
		notFound(w, r)
		return
	}
	key := thumbKey(target, f)
	data, known := l.Thumbs.Get(key)
	if !known {
		data = l.make(r, key, f)
	}
	// The wait may have used up the server's own limit, also for a 404. If this
	// cannot be set, that one stays.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(l.WriteLimit))
	// The session may have ended while this request waited its turn.
	if data == nil || !l.Links.Activity(target) {
		notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Disposition", media.Inline)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := w.Write(data); errors.Is(err, os.ErrDeadlineExceeded) {
		l.stopped(r, "the client was too slow")
	}
}

// make makes the thumbnail and keeps it, or that there is none. It returns nil
// if there is none, now or for good. Only one runs at a time, because each may
// take most of the memory that Shelf has (threat D5).
func (l listener) make(r *http.Request, key [32]byte, f *fsroot.Contents) []byte {
	ctx := r.Context()
	select {
	case l.slot <- struct{}{}:
	case <-ctx.Done(): // the client left
		return nil
	}
	defer func() { <-l.slot }()
	// The request before this one may have made it.
	if data, known := l.Thumbs.Get(key); known {
		return data
	}
	data, err := l.thumbnail(ctx, f, f.Size)
	if err == nil {
		l.Thumbs.Put(key, data)
		return data
	}
	if failure, ok := errors.AsType[*media.Failure](err); ok {
		log := l.Log.Info
		if failure.Panic {
			log = l.Log.Error
		}
		log("file has no thumbnail", "request_id", reqlog.ID(ctx), "error", failure.Why)
		l.Thumbs.Put(key, nil)
	} else if ctx.Err() == nil {
		l.fault(r, err)
	}
	return nil
}

// thumbKey is the key of a file's thumbnail. Each field has its length in front,
// so no two lists of fields give the same bytes, and a file that changes gets
// another key.
func thumbKey(t viewlink.Target, f *fsroot.Contents) [32]byte {
	number := func(n int64) string {
		return string(binary.BigEndian.AppendUint64(nil, uint64(n))) // #nosec G115 -- the same 64 bits
	}
	var b []byte
	for _, field := range []string{
		number(thumbFormat), t.Folder, t.Path, number(f.Size), number(f.ModTime.Unix()) + number(int64(f.ModTime.Nanosecond())),
	} {
		b = binary.BigEndian.AppendUint64(b, uint64(len(field)))
		b = append(b, field...)
	}
	return sha256.Sum256(b)
}
