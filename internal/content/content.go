// Package content is the files listener. It sends the contents of the users'
// files, always with the headers that keep them from running as a page (INV-05).
// A viewing link is the only proof of access it takes: it never reads a cookie
// or a login (AD-2). The review of E02 sets its rules, and docs/routes.md
// describes them.
package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/identity"
	"github.com/zttimmerman/shelf/internal/media"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/viewlink"
)

// Opener opens files in named folders. *fsroot.Roots is the real one.
type Opener interface {
	Open(folder, path string) (*fsroot.Contents, error)
}

// Options configure the files listener. All are required.
type Options struct {
	Trusted []netip.Addr // the same proxies as on the app listener (INV-10)
	Links   *viewlink.Links
	Files   Opener
	Thumbs  Thumbs
	Log     *slog.Logger

	// WriteLimit is how long the client may take over one write of a file, of up
	// to 64 KB. A response may take as long as it needs (threat D2).
	WriteLimit time.Duration

	// thumbnail stands in for media.Thumbnail in this package's tests.
	thumbnail func(ctx context.Context, file io.Reader, size int64) ([]byte, error)
}

type listener struct {
	Options
	slot chan struct{} // holds the one thumbnail decode that may run
}

// Routes returns the files listener's route registry.
func Routes(o Options) *authz.Registry {
	if o.thumbnail == nil {
		o.thumbnail = media.Thumbnail
	}
	l := listener{o, make(chan struct{}, 1)}
	g := authz.NewFiles(l.authorize)
	g.Add(authz.Route{Method: http.MethodGet, Pattern: viewlink.Prefix + "{link}", Access: authz.ViewingLink, Handler: http.HandlerFunc(l.file)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: viewlink.Prefix + "{link}" + viewlink.Thumb, Access: authz.ViewingLink, Handler: http.HandlerFunc(l.thumb)})
	return g
}

// Handler returns the files listener's handler, or an error if the route audit
// fails. It must run inside reqlog.Middleware, with ErrorPage.
func Handler(o Options) (http.Handler, error) { return handler(o, Routes(o)) }

func handler(o Options, g *authz.Registry) (http.Handler, error) {
	h, err := g.Handler()
	if err != nil {
		return nil, err
	}
	h = identity.Filter(o.Trusted, h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w.Header())
		h.ServeHTTP(w, r)
	}), nil
}

// setHeaders sets what every response carries, errors included. A file's own
// type and disposition replace the ones here.
func setHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-site")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", media.Inline) // an error is a text to read
}

// ErrorPage is the files listener's reqlog.ErrorPage. Only a panic gets here:
// every refusal is notFound.
func ErrorPage(w http.ResponseWriter, status int, requestID string) error {
	setHeaders(w.Header()) // the handler may have set a file's
	w.WriteHeader(status)
	_, _ = io.WriteString(w, http.StatusText(status)+"\nRequest ID: "+requestID+"\n") // a write error means the client went away
	return nil
}

// notFound is the one answer to every request that gets no file. The registry
// gives the same one where there is no route, so nothing tells them apart.
func notFound(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }

type targetKey struct{}

// authorize is the files listener's authz.Authorizer. It puts the link's target
// in the request's context.
func (l listener) authorize(_ authz.Access, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The link as it was sent. PathValue would undo percent-encoding, and
		// then one link would have many spellings.
		link, _, _ := strings.Cut(strings.TrimPrefix(r.URL.EscapedPath(), viewlink.Prefix), "/")
		target, ok := l.Links.Verify(link)
		if !ok || !fsroot.ValidPath(target.Path) {
			notFound(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, target)))
	})
}

// file sends the link's own file, or the range of it that the client asks for.
func (l listener) file(w http.ResponseWriter, r *http.Request) {
	target, _ := r.Context().Value(targetKey{}).(viewlink.Target)
	f, err := l.Files.Open(target.Folder, target.Path)
	if err != nil {
		if !errors.Is(err, fsroot.ErrNotFound) {
			l.fault(r, err)
		}
		notFound(w, r)
		return
	}
	defer func() { _ = f.Close() }() // it was only read

	part, partial := span{0, f.Size}, false
	// Only GET has ranges. Shelf sends no validator, so an If-Range never matches
	// and asks for the whole file.
	if r.Method == http.MethodGet && len(r.Header.Values("If-Range")) == 0 {
		if s, ok := parseRange(r.Header.Values("Range"), f.Size); ok {
			part, partial = s, true
		}
	}
	if partial && part.length == 0 {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", f.Size))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		_, _ = io.WriteString(w, http.StatusText(http.StatusRequestedRangeNotSatisfiable)+"\n") // a write error means the client went away
		return
	}

	// The first read comes before the headers, so that a file that cannot be
	// read there still gets the 404.
	buf := make([]byte, 64<<10)
	n := 0
	if part.length > 0 {
		if part.start > 0 {
			_, err = f.Seek(part.start, io.SeekStart)
		}
		if err == nil {
			n, err = read(f, buf[:min(int64(len(buf)), part.length)])
		}
		if err != nil {
			l.fault(r, err)
			notFound(w, r)
			return
		}
	}

	t := media.TypeOf(target.Path)
	w.Header().Set("Content-Type", t.MediaType)
	w.Header().Set("Content-Disposition", disposition(t, path.Base(target.Path)))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(part.length, 10))
	status := http.StatusOK
	if partial {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", part.start, part.start+part.length-1, f.Size))
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	conn := http.NewResponseController(w)
	for left := part.length; left > 0; {
		// A write must finish within WriteLimit, so this counts activity, and
		// stops for a session that has ended, at least that often (INV-08). It
		// also cuts off a client slower than roughly 1 to 3 KB/s.
		// Where a return leaves the response short, net/http closes the
		// connection, so that the client cannot take it for complete.
		if !l.Links.Activity(target) {
			l.stopped(r, "the session ended")
			return
		}
		// If it cannot be set, the last limit stays.
		_ = conn.SetWriteDeadline(time.Now().Add(l.WriteLimit))
		if _, err := w.Write(buf[:n]); err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				l.stopped(r, "the client was too slow")
			}
			return // or the client went away
		}
		if left -= int64(n); left == 0 {
			return
		}
		if n, err = read(f, buf[:min(int64(len(buf)), left)]); err != nil {
			l.fault(r, err)
			// Close the connection, so that the client cannot take the file for
			// complete.
			panic(http.ErrAbortHandler)
		}
	}
}

// read reads at least one byte. The caller expects more of the file, so its end
// is an error too.
func read(f io.Reader, buf []byte) (int, error) {
	n, err := io.ReadAtLeast(f, buf, 1)
	if errors.Is(err, io.EOF) {
		err = errors.New("the file is shorter than when it was opened")
	}
	return n, err
}

// disposition is the Content-Disposition of a file. An attachment also gives
// the file's name. mime quotes or encodes it, so that no name can add or end a
// header.
func disposition(t media.Type, name string) string {
	if t.Disposition != media.Attachment {
		return t.Disposition
	}
	return mime.FormatMediaType(media.Attachment, map[string]string{"filename": name})
}

// stopped logs why Shelf stopped a response that had begun.
func (l listener) stopped(r *http.Request, why string) {
	l.Log.Info("file response stopped: "+why, "request_id", reqlog.ID(r.Context()))
}

// fault logs why the server cannot read a file, without its path. The client
// gets a 404 like any other (E02-REQ-20).
func (l listener) fault(r *http.Request, err error) {
	l.Log.Error("linked file could not be read", "request_id", reqlog.ID(r.Context()), "error", err.Error())
}
