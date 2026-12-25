package web

import (
	"crypto/subtle"
	"net/http"

	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/reqlog"
)

// CSRFHeader carries the CSRF token. A form field is never read: parsing one
// can write temp files outside fsroot (docs/ci-gates.md, Known gaps).
const CSRFHeader = "X-CSRF-Token"

// TokenFunc returns the CSRF token the request's session expects, or "" when
// there is none, which refuses the request.
type TokenFunc func(*http.Request) string

// CSRF returns the guard for change routes (INV-07). A request passes only
// with exactly one Origin header equal to appOrigin, port included, and
// exactly one token equal to the expected one. A nil expected refuses all.
func CSRF(appOrigin string, expected TokenFunc) authz.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !sameOrigin(r, appOrigin) || !validToken(r, expected) {
				reqlog.Error(w, r, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func sameOrigin(r *http.Request, appOrigin string) bool {
	o := r.Header.Values("Origin")
	return appOrigin != "" && len(o) == 1 && o[0] == appOrigin
}

func validToken(r *http.Request, expected TokenFunc) bool {
	if expected == nil {
		return false
	}
	want, got := expected(r), r.Header.Values(CSRFHeader)
	return want != "" && len(got) == 1 && subtle.ConstantTimeCompare([]byte(got[0]), []byte(want)) == 1
}
