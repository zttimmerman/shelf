// Package session holds the signed-in sessions, in memory only (INV-08, AD-5):
// a restart ends them all.
package session

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"sync"
	"time"
)

// A session ends after IdleLimit without activity, and at AbsoluteLimit
// whatever happens.
const (
	IdleLimit     = time.Hour
	AbsoluteLimit = 12 * time.Hour
)

// CookieName is the session cookie. With the __Host- prefix, a browser takes it
// only over HTTPS, for this host and for the whole site.
const CookieName = "__Host-session"

// Session is a copy of one session. ID and CSRF are secrets. They and
// Link never go in a log line (INV-14).
type Session struct {
	ID    string
	Login string
	CSRF  string // the token every change request must carry (INV-07)
	Link  string // names the session in its viewing links, and works nowhere else

	created, used time.Time
}

func (s Session) ended(now time.Time) bool {
	return now.Sub(s.used) >= IdleLimit || now.Sub(s.created) >= AbsoluteLimit
}

// Cookie returns the cookie that carries the session. It has no expiry of its
// own: the store enforces the limits.
func (s Session) Cookie() *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    s.ID,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

// FromRequest returns the session ID the request carries, or "" unless it has
// exactly one session cookie.
func FromRequest(r *http.Request) string {
	if c := r.CookiesNamed(CookieName); len(c) == 1 {
		return c[0].Value
	}
	return ""
}

// Store holds the sessions. It may be used by several goroutines.
type Store struct {
	now func() time.Time

	mu       sync.Mutex
	sessions map[string]Session // by ID
	links    map[string]string  // the ID of the session with this Link
}

// NewStore returns an empty store. now is the clock, time.Now outside tests.
func NewStore(now func() time.Time) *Store {
	return &Store{
		// Round drops the monotonic reading, which stops while the host sleeps.
		now:      func() time.Time { return now().Round(0) },
		sessions: map[string]Session{},
		links:    map[string]string{},
	}
}

// Create starts a session for login, always with a new ID (threat S4). It also
// removes every ended session, so those do not pile up.
func (s *Store) Create(login string) Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, x := range s.sessions {
		if x.ended(now) {
			s.end(x)
		}
	}
	n := Session{ID: token(), Login: login, CSRF: token(), Link: token(), created: now, used: now}
	s.sessions[n.ID] = n
	s.links[n.Link] = n.ID
	return n
}

// end removes a session. The caller holds the mutex.
func (s *Store) end(x Session) {
	delete(s.sessions, x.ID)
	delete(s.links, x.Link)
}

// Resume returns the active session with this ID, and counts as activity. If
// the session belongs to another login, Resume ends it.
func (s *Store) Resume(id, login string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.touch(id)
	if ok && x.Login != login {
		s.end(x)
		return Session{}, false
	}
	return x, ok
}

// Activity counts as activity in the session with this Link, and reports
// whether it is still active. It extends the idle limit, never the absolute one.
// Requests on the files port use it to keep a session alive while a video plays
// (viewing links ADR).
func (s *Store) Activity(link string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.links[link]
	if ok {
		_, ok = s.touch(id)
	}
	return ok
}

// touch returns the session if it is active and marks it used, or removes it
// if it has ended. The caller holds the mutex.
func (s *Store) touch(id string) (Session, bool) {
	x, ok := s.sessions[id]
	if !ok {
		return Session{}, false
	}
	now := s.now()
	if x.ended(now) {
		s.end(x)
		return Session{}, false
	}
	x.used = now
	s.sessions[id] = x
	return x, true
}

// token returns 256 random bits as text.
func token() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails: crypto/rand stops the program instead
	return base64.RawURLEncoding.EncodeToString(b)
}
