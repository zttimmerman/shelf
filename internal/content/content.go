// Package content is the files listener. It sends the contents of the users'
// files, always with the headers that keep them from running as a page (INV-05).
// A viewing link is the only proof of access it takes: it never reads a cookie
// or a login (AD-2). The review of E02 sets its rules, and docs/routes.md
// describes them.
package content

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"path"
	"strconv"
	"strings"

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
	Log     *slog.Logger
}

type listener struct{ Options }

// Routes returns the files listener's route registry.
func Routes(o Options) *authz.Registry {
	l := listener{o}
	g := authz.NewFiles(l.authorize)
	g.Add(authz.Route{Method: http.MethodGet, Pattern: viewlink.Prefix + "{link}", Access: authz.ViewingLink, Handler: http.HandlerFunc(l.file)})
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

// file sends the link's own file.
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

	// The first read comes before the headers, so that a file that cannot be
	// read still gets the 404.
	buf := make([]byte, 64<<10)
	n, err := 0, error(nil)
	if f.Size > 0 {
		if n, err = read(f, buf); err != nil {
			l.fault(r, err)
			notFound(w, r)
			return
		}
	}

	t := media.TypeOf(target.Path)
	w.Header().Set("Content-Type", t.MediaType)
	w.Header().Set("Content-Disposition", disposition(t, path.Base(target.Path)))
	w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	for left := f.Size; left > 0; {
		chunk := buf[:min(int64(n), left)]
		if _, err := w.Write(chunk); err != nil {
			return // the client went away, or took too long
		}
		if left -= int64(len(chunk)); left == 0 {
			return
		}
		if n, err = read(f, buf); err != nil {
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

// fault logs why the server cannot read a file, without its path. The client
// gets a 404 like any other (E02-REQ-20).
func (l listener) fault(r *http.Request, err error) {
	l.Log.Error("linked file could not be read", "request_id", reqlog.ID(r.Context()), "error", err.Error())
}
