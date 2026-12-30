package session

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newStore() (*Store, *clock) {
	c := &clock{time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
	return NewStore(c.now), c
}

func TestLimits(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps int           // activity calls
		every time.Duration // between them
		then  time.Duration // before the check
		want  bool
	}{
		{"59 min idle", 0, 0, 59 * time.Minute, true},
		{"a moment under 60 min idle", 0, 0, time.Hour - 1, true},
		{"60 min idle", 0, 0, time.Hour, false},
		{"61 min idle", 0, 0, 61 * time.Minute, false},
		{"activity every 5 s past 61 min", 12*61 + 1, 5 * time.Second, 0, true},
		{"60 min idle after activity", 100, time.Minute, time.Hour, false},
		{"activity just under 12 h", 23, 30 * time.Minute, 30*time.Minute - 1, true},
		{"activity up to 12 h", 23, 30 * time.Minute, 30 * time.Minute, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			for what, active := range map[string]func(*Store, Session) bool{
				"Resume":   func(s *Store, x Session) bool { _, ok := s.Resume(x.ID, "alice"); return ok },
				"Activity": func(s *Store, x Session) bool { return s.Activity(x.Link) },
			} {
				s, clk := newStore()
				x := s.Create("alice")
				for range c.steps {
					clk.advance(c.every)
					if !active(s, x) {
						t.Fatalf("%s: ended early, at %s", what, clk.t)
					}
				}
				clk.advance(c.then)
				if got := active(s, x); got != c.want {
					t.Errorf("%s: active = %v, want %v", what, got, c.want)
				}
				if !c.want && active(s, x) {
					t.Errorf("%s: an ended session came back", what)
				}
			}
		})
	}
}

// TestWallClock: a monotonic reading stops while the host sleeps, so a session
// timed with one could outlive its limits. String shows a reading as "m=".
func TestWallClock(t *testing.T) {
	s := NewStore(time.Now)
	x := s.Create("alice")
	resumed, ok := s.Resume(x.ID, "alice")
	if !ok {
		t.Fatal("no session")
	}
	for name, at := range map[string]time.Time{"created": x.created, "used": x.used, "used after Resume": resumed.used, "now": s.now()} {
		if strings.Contains(at.String(), "m=") {
			t.Errorf("%s has a monotonic reading: %s", name, at)
		}
	}
}

func TestResume(t *testing.T) {
	s, _ := newStore()
	a, b := s.Create("alice"), s.Create("alice")
	got, ok := s.Resume(a.ID, "alice")
	if !ok || got.ID != a.ID || got.Login != "alice" || got.CSRF != a.CSRF {
		t.Fatalf("Resume: %v", ok)
	}
	for _, login := range []string{"bob", ""} {
		x := s.Create("alice")
		if got, ok := s.Resume(x.ID, login); ok || got != (Session{}) {
			t.Errorf("login %q resumed alice's session", login)
		}
		if s.Activity(x.Link) {
			t.Errorf("login %q did not end alice's viewing links", login)
		}
		if _, ok := s.Resume(x.ID, "alice"); ok {
			t.Errorf("login %q did not end alice's session", login)
		}
	}
	if !s.Activity(b.Link) {
		t.Error("ending one session ended another")
	}
	for _, id := range []string{"", "chosen"} {
		if _, ok := s.Resume(id, "alice"); ok || s.Activity(id) {
			t.Errorf("ID %q is a session", id)
		}
	}
}

// TestLinkIsNotTheSession: the ID in the cookie and the one in viewing links
// never stand in for each other (E02-REQ-10).
func TestLinkIsNotTheSession(t *testing.T) {
	s, _ := newStore()
	x := s.Create("alice")
	if _, ok := s.Resume(x.Link, "alice"); ok {
		t.Error("a link ID works as a session ID")
	}
	if s.Activity(x.ID) || s.Activity(x.CSRF) || s.Activity("") {
		t.Error("another secret works as a link ID")
	}
	if !s.Activity(x.Link) {
		t.Error("the link ID does not work")
	}
}

func TestIDsAreNewAndLong(t *testing.T) {
	s, _ := newStore()
	seen := map[string]bool{}
	for range 100 {
		x := s.Create("alice")
		for _, v := range []string{x.ID, x.CSRF, x.Link} {
			if b, err := base64.RawURLEncoding.DecodeString(v); err != nil || len(b) != 32 || seen[v] {
				t.Fatalf("token is not 32 new bytes: %d bytes, %v", len(b), err)
			}
			seen[v] = true
		}
	}
}

func TestCreateSweepsEndedSessions(t *testing.T) {
	s, clk := newStore()
	for range 5 {
		s.Create("alice")
	}
	clk.advance(30 * time.Minute)
	kept := s.Create("bob")
	clk.advance(30 * time.Minute)
	s.Create("alice")
	if len(s.sessions) != 2 || len(s.links) != 2 || !s.Activity(kept.Link) {
		t.Errorf("%d sessions held, want bob's and the new one", len(s.sessions))
	}
}

func TestCookie(t *testing.T) {
	s, _ := newStore()
	x := s.Create("alice")
	if got, want := x.Cookie().String(), CookieName+"="+x.ID+"; Path=/; HttpOnly; Secure; SameSite=Lax"; got != want {
		t.Error("the cookie does not have exactly the INV-08 attributes")
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if FromRequest(r) != "" {
		t.Error("an ID with no cookie")
	}
	r.AddCookie(x.Cookie())
	if FromRequest(r) != x.ID {
		t.Error("the cookie does not come back")
	}
	r.AddCookie(Session{ID: "other"}.Cookie())
	if FromRequest(r) != "" {
		t.Error("an ID from two cookies")
	}
}

func TestConcurrentUse(t *testing.T) {
	s := NewStore(time.Now)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			for range 50 {
				x := s.Create("alice")
				if !s.Activity(x.Link) {
					t.Error("a new session is not active")
				}
				if _, ok := s.Resume(x.ID, "bob"); ok {
					t.Error("resumed for another login")
				}
			}
		})
	}
	wg.Wait()
}
