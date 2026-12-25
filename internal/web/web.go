// Package web is the app listener: its routes, the CSRF guard and the headers
// every app response carries.
package web

import (
	"io"
	"net/http"

	"github.com/zttimmerman/shelf/internal/authz"
	assets "github.com/zttimmerman/shelf/web"
)

// Options configure the app listener.
type Options struct {
	AppOrigin   string // for the INV-07 Origin check
	FilesOrigin string // for the INV-06 CSP
	ReadOnly    bool
	Authorize   authz.Authorizer // nil refuses every route that is not public
	CSRFToken   TokenFunc        // nil refuses every change
}

// Routes returns the app listener's route registry.
func Routes(o Options) *authz.Registry {
	g := authz.NewApp(authz.Options{
		ReadOnly:  o.ReadOnly,
		Authorize: o.Authorize,
		CSRF:      CSRF(o.AppOrigin, o.CSRFToken),
	})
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
// fails.
func Handler(o Options) (http.Handler, error) {
	h, err := Routes(o).Handler()
	if err != nil {
		return nil, err
	}
	return Headers(o.FilesOrigin, h), nil
}
