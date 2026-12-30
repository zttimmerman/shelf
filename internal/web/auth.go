package web

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/identity"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/viewlink"
)

// The audit values of a sign-in (docs/audit.md).
const (
	actionSignIn  = "sign-in"
	resultOK      = "ok"
	resultRefused = "refused"
)

// auth signs requests in and checks what they may reach.
type auth struct {
	grants      *authz.Grants
	sessions    *session.Store
	links       *viewlink.Links
	filesOrigin string // where the files listener is, for the browser
	audit       func(audit.Entry) error
	folders     Folders
	log         *slog.Logger
}

type sessionKey struct{}

// current returns the session the authorizer put in the request's context, or
// an empty one on a public route.
func current(r *http.Request) session.Session {
	s, _ := r.Context().Value(sessionKey{}).(session.Session)
	return s
}

// csrfToken is the TokenFunc for the CSRF guard.
func csrfToken(r *http.Request) string { return current(r).CSRF }

// authorize is the app listener's authz.Authorizer. On every request it checks
// the identity, then the session, then the route's access.
func (a *auth) authorize(access authz.Access, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := a.signIn(w, r)
		if !ok {
			return
		}
		if access != authz.SignedIn {
			// A folder that is not granted and one that does not exist get the
			// same answer (threat I1), and so does a route with no {folder}.
			if !a.grants.Allows(s.Login, r.PathValue("folder"), access) {
				reqlog.Error(w, r, http.StatusNotFound)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)))
	})
}

// signIn returns the request's session, or a new one if a listed login has
// none. If it returns false, it has answered the request.
func (a *auth) signIn(w http.ResponseWriter, r *http.Request) (session.Session, bool) {
	login, named := identity.Login(r) // "" if there is none, which matches no session
	s, active := a.sessions.Resume(session.FromRequest(r), login)
	if !named || !a.grants.Listed(login) {
		if err := a.record(r, login, resultRefused); err != nil {
			a.logError(r, "a refused sign-in was not audited", err)
		}
		reqlog.Error(w, r, http.StatusForbidden)
		return session.Session{}, false
	}
	if active {
		return s, true
	}
	if crossSiteLoad(r) {
		reqlog.Error(w, r, http.StatusForbidden)
		return session.Session{}, false
	}
	// The entry comes first: with no record, there is no session (INV-13).
	if err := a.record(r, login, resultOK); err != nil {
		a.fail(w, r, "sign-in failed", err)
		return session.Session{}, false
	}
	s = a.sessions.Create(login)
	http.SetCookie(w, s.Cookie())
	return s, true
}

// crossSiteLoad reports whether a page on another site made the browser send
// the request, other than by opening Shelf as a page of its own. Such a request
// carries the login but, with SameSite=Lax, no cookie, so it would sign in
// again each time. A client that sends no Sec-Fetch headers is not a browser
// Shelf can tell this about, and signs in.
func crossSiteLoad(r *http.Request) bool {
	return r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.Header.Get("Sec-Fetch-Dest") != "document"
}

// record writes the audit entry for a sign-in.
func (a *auth) record(r *http.Request, login, result string) error {
	return a.audit(audit.Entry{
		RequestID: reqlog.ID(r.Context()),
		Subject:   login,
		SourceIP:  identity.SourceIP(r),
		Action:    actionSignIn,
		Result:    result,
	})
}

// fail answers 500. Only the log says why, under the request's ID (INV-14).
func (a *auth) fail(w http.ResponseWriter, r *http.Request, msg string, err error) {
	a.logError(r, msg, err)
	reqlog.Error(w, r, http.StatusInternalServerError)
}

func (a *auth) logError(r *http.Request, msg string, err error) {
	a.log.Error(msg, "request_id", reqlog.ID(r.Context()), "error", err.Error())
}
