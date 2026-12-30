package content

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/session"
)

// endless is a file of zeros, larger than any buffer on the way to the client.
type endless struct{}

const endlessSize = 1 << 30

func (endless) Read(b []byte) (int, error) { clear(b); return len(b), nil }

// server runs the listener's handler and counts what runs in it.
type server struct {
	*httptest.Server
	handlers, conns atomic.Int32
}

func serve(t *testing.T, e *env) *server {
	t.Helper()
	s := &server{}
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handlers.Add(1)
		defer s.handlers.Add(-1)
		e.h.ServeHTTP(w, r)
	}))
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			s.conns.Add(1)
		case http.StateClosed:
			s.conns.Add(-1)
		}
	}
	s.Start()
	t.Cleanup(s.Close)
	return s
}

// ask sends a GET on a new connection and reads the answer's headers.
func (s *server) ask(t *testing.T, link string) (net.Conn, *http.Response) {
	t.Helper()
	c, err := net.Dial("tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := io.WriteString(c, "GET /f/"+link+" HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReaderSize(c, 16), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, resp
}

// wantIdle waits until no handler runs and no connection is open.
func (s *server) wantIdle(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); s.handlers.Load() != 0 || s.conns.Load() != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d handlers and %d connections left", s.handlers.Load(), s.conns.Load())
		}
	}
}

// wantStopped checks that the log says once, under the request's ID, why Shelf
// stopped the response, and has nothing else. With no reason, it has no line.
func (e *env) wantStopped(t *testing.T, why string) {
	t.Helper()
	got := e.faults()
	if why == "" {
		if len(got) != 0 {
			t.Errorf("lines in the log: %q", got)
		}
		return
	}
	if len(got) != 1 || !strings.Contains(got[0], `"level":"INFO","msg":"file response stopped: `+why+`","request_id":"`) || strings.Contains(got[0], "a.mp4") {
		t.Fatalf("log %s, want one line that says %q", &e.log, why)
	}
	_, id, _ := strings.Cut(got[0], `"request_id":"`)
	if id, _, _ = strings.Cut(id, `"`); id == "" || strings.Count(e.log.String(), id) != 2 {
		t.Errorf("the reason is not under the request's ID: %s", &e.log)
	}
}

// TestStuckClient: a client that takes nothing for the limit loses the
// connection, and nothing is left behind (E02-REQ-27, threat D2).
func TestStuckClient(t *testing.T) {
	const limit = 300 * time.Millisecond
	e := newEnvWith(t, func(o *Options) { o.WriteLimit = limit })
	e.open = func() *fsroot.Contents { return e.contents(endless{}, endlessSize) }
	s := serve(t, e)
	link := e.link(t, "media", "a.mp4")
	begin := time.Now()
	c, resp := s.ask(t, link)
	if resp.StatusCode != 200 || resp.ContentLength != endlessSize {
		t.Fatalf("%d, %d bytes", resp.StatusCode, resp.ContentLength)
	}
	s.wantIdle(t) // while the client still holds its end open
	if d := time.Since(begin); d < limit {
		t.Errorf("closed after %s, before the limit of %s", d, limit)
	}
	if n, err := io.Copy(io.Discard, resp.Body); err == nil || n >= endlessSize {
		t.Errorf("the client got %d bytes and %v, want a broken response", n, err)
	}
	_ = c.Close()
	s.Close() // the log is complete now
	e.wantClosed(t, "a stuck client")
	e.wantNoLink(t, "a stuck client", link)
	e.wantStopped(t, "the client was too slow")
}

// TestEarlyLeaver: the log has the bytes that were sent, not the file's size
// (E02-REQ-25).
func TestEarlyLeaver(t *testing.T) {
	e := newEnv(t)
	read := &counter{Reader: endless{}}
	e.open = func() *fsroot.Contents { return e.contents(read, endlessSize) }
	s := serve(t, e)
	link := e.link(t, "media", "a.mp4")
	c, resp := s.ask(t, link)
	const taken = 1 << 20
	if _, err := io.CopyN(io.Discard, resp.Body, taken); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	s.wantIdle(t)
	s.Close() // the log is complete now
	// The last chunk that was read may not have been sent, or only in part.
	if got := int64(e.lastBytes(t)); got < taken || got > read.n || got < read.n-64<<10 {
		t.Errorf("%d bytes in the log, but the client took %d and %d were read", got, taken, read.n)
	}
	e.wantClosed(t, "an early leaver")
	e.wantNoLink(t, "an early leaver", link)
	e.wantStopped(t, "")
}

type counter struct {
	io.Reader
	n int64
}

func (c *counter) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.n += int64(n)
	return n, err
}

// playing is a file whose every byte takes 30 seconds of the clock to play.
type playing struct{ e *env }

func (p playing) Read(b []byte) (int, error) {
	p.e.clock = p.e.clock.Add(30 * time.Second)
	b[0] = 'x'
	return 1, nil
}

// TestLongPlay: one response of three hours keeps its session (E02-REQ-28).
func TestLongPlay(t *testing.T) {
	e := newEnv(t)
	const size = 3 * 60 * 2
	e.open = func() *fsroot.Contents { return e.contents(playing{e}, size) }
	begin := e.clock
	rec := e.get(e.link(t, "media", "a.mp4"))
	if rec.Code != 200 || rec.Body.Len() != size || e.clock.Sub(begin) != 3*time.Hour {
		t.Fatalf("%d, %d bytes in %s", rec.Code, rec.Body.Len(), e.clock.Sub(begin))
	}
	if len(e.calls) != 1 {
		t.Errorf("%d requests, want one", len(e.calls))
	}
	e.clock = e.clock.Add(session.IdleLimit - time.Second)
	if _, ok := e.store.Resume(e.s.ID, "alice"); !ok {
		t.Error("the session ended while its file played")
	}
}

// TestSessionEndsMidResponse: the response stops within a minute of the
// session's end, and the connection closes (E02-REQ-29, INV-08).
func TestSessionEndsMidResponse(t *testing.T) {
	for name, c := range map[string]struct {
		after time.Duration // the session's end, from the start of the response
		end   func(*env)    // ends it, if it does not end by itself
	}{
		"12 hours":      {session.AbsoluteLimit, nil},
		"another login": {time.Hour, func(e *env) { e.store.Resume(e.s.ID, "bob") }},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			begin := e.clock
			file := readerFunc(func(b []byte) (int, error) {
				n, err := playing{e}.Read(b)
				if c.end != nil && e.clock.Sub(begin) == c.after {
					c.end(e)
				}
				return n, err
			})
			const size = 13 * 60 * 2
			e.open = func() *fsroot.Contents { return e.contents(file, size) }
			s := serve(t, e)
			link := e.link(t, "media", "a.mp4")
			_, resp := s.ask(t, link)
			got, err := io.ReadAll(resp.Body)
			if resp.StatusCode != 200 || resp.ContentLength != size || !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("%d, %d bytes of %d, %v; want a broken response", resp.StatusCode, len(got), resp.ContentLength, err)
			}
			s.wantIdle(t)
			s.Close() // the log is complete now
			if want := int(c.after/(30*time.Second)) - 1; len(got) != want || strings.Trim(string(got), "x") != "" {
				t.Errorf("%d bytes, want %d", len(got), want)
			}
			if d := e.clock.Sub(begin) - c.after; d < 0 || d > time.Minute {
				t.Errorf("stopped %s after the session ended", d)
			}
			if e.lastBytes(t) != len(got) {
				t.Errorf("%d bytes in the log, want %d", e.lastBytes(t), len(got))
			}
			e.wantClosed(t, name)
			e.wantNoLink(t, name, link)
			e.wantStopped(t, "the session ended")
			want404(t, "the link after the end", e.get(link))
		})
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }
