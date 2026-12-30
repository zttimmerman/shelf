// Package web is the app listener: its routes and pages, sign-in, the CSRF
// guard and the headers every app response carries.
package web

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/config"
	"github.com/zttimmerman/shelf/internal/identity"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/viewlink"
	assets "github.com/zttimmerman/shelf/web"
)

// Options configure the app listener. All are required.
type Options struct {
	Config   *config.Config
	Sessions *session.Store
	Links    *viewlink.Links         // for the same Sessions, and shared with the files listener
	Audit    func(audit.Entry) error // an error means nothing was recorded
	Folders  Folders
	Log      *slog.Logger
}

// Routes returns the app listener's route registry.
func Routes(o Options) *authz.Registry {
	a := &auth{grants: authz.NewGrants(o.Config), sessions: o.Sessions, links: o.Links, filesOrigin: o.Config.FilesOrigin(),
		audit: o.Audit, folders: o.Folders, log: o.Log}
	g := authz.NewApp(authz.Options{
		ReadOnly:  o.Config.ReadOnly,
		Authorize: a.authorize,
		CSRF:      CSRF(o.Config.AppOrigin(), csrfToken),
	})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: "/{$}", Access: authz.SignedIn, Handler: http.HandlerFunc(a.home)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: "/browse/{folder}", Access: authz.View, Handler: top(a.list)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: "/browse/{folder}/{path...}", Access: authz.View, Handler: below(a.list)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: "/search/{folder}", Access: authz.View, Handler: top(a.search)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: "/search/{folder}/{path...}", Access: authz.View, Handler: below(a.search)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: "/view/{folder}/{path...}", Access: authz.View, Handler: below(a.view)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: "/healthz", Access: authz.Public, Handler: http.HandlerFunc(healthz)})
	g.Add(authz.Route{Method: http.MethodGet, Pattern: assets.StaticPrefix + "{name}", Access: authz.Public, Handler: assets.StaticHandler()})
	return g
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, "ok\n") // a write error means the client went away
}

// CSP is the INV-06 policy for app responses.
func CSP(filesOrigin string) string {
	return "default-src 'self'; script-src 'self'; style-src 'self'; " +
		"img-src 'self' " + filesOrigin + "; media-src 'self' " + filesOrigin + "; " +
		"object-src 'none'; frame-ancestors 'none'; base-uri 'none'"
}

// Headers sets the CSP and nosniff on every response, errors included.
func Headers(filesOrigin string, next http.Handler) http.Handler {
	csp := CSP(filesOrigin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// Handler returns the app listener's handler, or an error if the route audit
// fails. It must run inside reqlog.Middleware, with ErrorPage.
func Handler(o Options) (http.Handler, error) {
	h, err := Routes(o).Handler()
	if err != nil {
		return nil, err
	}
	return Headers(o.Config.FilesOrigin(), identity.Filter(o.Config.TrustedProxies, h)), nil
}
