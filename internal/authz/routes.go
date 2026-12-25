// Package authz owns the route registry: every route declares the access it
// needs, and a route that does not is refused (INV-03). docs/routes.md is the
// contract.
package authz

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/zttimmerman/shelf/internal/reqlog"
)

// Access is what a route needs before its handler runs.
type Access string

// The access names. ViewingLink is for the files listener; the others are for
// the app listener.
const (
	Public      Access = "public"       // anyone; only patterns in publicPatterns
	SignedIn    Access = "signed-in"    // any listed account
	View        Access = "view"         // view access to the folder in the path
	Modify      Access = "modify"       // modify access to the folder in the path
	ViewingLink Access = "viewing-link" // a valid viewing link
)

// publicPatterns are the INV-03 public routes that exist in v1. The other
// ones INV-03 names (/login, /oidc/callback, /s/{token}) join with the
// features that need them.
var publicPatterns = []string{"/healthz", "/static/{name}"}

// Route is one route on a listener.
type Route struct {
	Method  string // GET, HEAD or POST
	Pattern string // a net/http path pattern, with no method or host
	Access  Access
	Change  bool // the route changes state: POST only, behind the CSRF guard
	Handler http.Handler
}

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Authorizer returns next behind a check that the request has access. It runs
// before the CSRF guard, so it can put the session in the request's context.
type Authorizer func(access Access, next http.Handler) http.Handler

// Options configure the app listener's registry.
type Options struct {
	ReadOnly  bool       // leave out every change route
	Authorize Authorizer // nil refuses every route that is not public
	CSRF      Middleware // guards every change route; nil fails the audit
}

// Registry holds one listener's routes.
type Registry struct {
	files  bool
	opts   Options
	routes []Route
}

// NewApp returns the app listener's registry.
func NewApp(o Options) *Registry { return &Registry{opts: o} }

// NewFiles returns the files listener's registry. It has no CSRF guard, so it
// can hold no change route.
func NewFiles(a Authorizer) *Registry {
	return &Registry{files: true, opts: Options{Authorize: a}}
}

// Add registers a route. In read-only mode a change route is left out.
func (g *Registry) Add(r Route) {
	if r.Change && g.opts.ReadOnly {
		return
	}
	g.routes = append(g.routes, r)
}

// Routes returns the registered routes.
func (g *Registry) Routes() []Route { return slices.Clone(g.routes) }

// Audit returns every registry rule that a route breaks. It runs in tests and,
// through Handler, at every start.
func (g *Registry) Audit() []error {
	var out []error
	mux := http.NewServeMux()
	for _, r := range g.routes {
		bad := func(msg string) {
			out = append(out, fmt.Errorf("route %q %q: %s", r.Method, r.Pattern, msg))
		}
		switch r.Access {
		case "":
			bad("declares no access")
		case ViewingLink:
			if !g.files {
				bad("viewing-link access is only for the files listener")
			}
		case Public, SignedIn, View, Modify:
			if g.files {
				bad("a files route must need a viewing link")
			} else if r.Access == Public && !slices.Contains(publicPatterns, r.Pattern) {
				bad("public, but not on the public allowlist")
			}
		default:
			bad("unknown access name")
		}

		switch r.Method {
		case http.MethodGet, http.MethodHead:
			if r.Change {
				bad("a change route must be POST")
			}
		case http.MethodPost:
			if !r.Change {
				bad("a POST route must be marked as a change")
			}
		default:
			bad("method must be GET, HEAD or POST")
		}
		if r.Change && g.opts.CSRF == nil {
			bad("change route with no CSRF guard")
		}

		if r.Handler == nil {
			bad("has no handler")
		}
		switch {
		case !strings.HasPrefix(r.Pattern, "/"):
			bad("pattern must start with /")
		case strings.HasSuffix(r.Pattern, "/"):
			bad("pattern matches a whole subtree; end it with {$} or {name...}")
		default:
			if !tryHandle(mux, r.Method+" "+r.Pattern) {
				bad("invalid pattern, or it conflicts with another route")
			}
		}
	}
	return out
}

// tryHandle reports whether mux accepts the pattern; ServeMux panics if not.
func tryHandle(mux *http.ServeMux, pattern string) (ok bool) {
	defer func() { ok = recover() == nil }()
	mux.Handle(pattern, http.NotFoundHandler())
	return
}

// guarded marks a registered route's handler, to tell it from the redirect
// handlers ServeMux makes up.
type guarded struct{ http.Handler }

// Handler returns the listener's handler, or an error if the audit fails.
//
// A path that is not canonical (//x, /a/../b, *) gets 404, never ServeMux's
// redirect. On the files listener everything without a route is the same fixed
// 404. The app listener answers 404 and 405 with reqlog.Error.
func (g *Registry) Handler() (http.Handler, error) {
	if errs := g.Audit(); len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	mux := http.NewServeMux()
	for _, r := range g.routes {
		mux.Handle(r.Method+" "+r.Pattern, guarded{g.guard(r)})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !canonical(r.URL.EscapedPath()) || !canonical(r.URL.Path) {
			g.unmatched(w, r, nil)
			return
		}
		h, pattern := mux.Handler(r)
		if _, ok := h.(guarded); !ok {
			if pattern != "" {
				h = nil // a redirect
			}
			g.unmatched(w, r, h)
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}

// unmatched answers a request that no route takes: 404, or on the app listener
// 405 if own, ServeMux's answer to the request, is one.
func (g *Registry) unmatched(w http.ResponseWriter, r *http.Request, own http.Handler) {
	if g.files {
		http.NotFound(w, r)
		return
	}
	status := http.StatusNotFound
	if own != nil {
		// Only ServeMux knows which methods the path allows.
		c := capture{header: http.Header{}}
		own.ServeHTTP(&c, r)
		if c.status == http.StatusMethodNotAllowed {
			status = c.status
			w.Header()["Allow"] = c.header["Allow"]
		}
	}
	reqlog.Error(w, r, status)
}

// capture keeps a response's status and headers, and drops its body.
type capture struct {
	header http.Header
	status int
}

func (c *capture) Header() http.Header         { return c.header }
func (c *capture) WriteHeader(status int)      { c.status = status }
func (c *capture) Write(b []byte) (int, error) { return len(b), nil }

// guard puts the route's checks in front of its handler.
func (g *Registry) guard(r Route) http.Handler {
	h := r.Handler
	if r.Change {
		h = g.opts.CSRF(h)
	}
	if r.Access == Public {
		return h
	}
	if g.opts.Authorize == nil {
		return http.HandlerFunc(g.refuse)
	}
	return g.opts.Authorize(r.Access, h)
}

func (g *Registry) refuse(w http.ResponseWriter, r *http.Request) {
	if g.files {
		http.NotFound(w, r)
		return
	}
	reqlog.Error(w, r, http.StatusForbidden)
}

// canonical reports whether ServeMux would leave p as it is. A trailing slash
// is allowed.
func canonical(p string) bool {
	if !strings.HasPrefix(p, "/") {
		return false
	}
	return p == "/" || path.Clean(p) == strings.TrimSuffix(p, "/")
}
