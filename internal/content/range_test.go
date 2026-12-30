package content

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/zttimmerman/shelf/internal/fsroot"
)

// The ways a request can ask for a range.
const (
	whole = "whole"
	none  = "none" // the range lies outside the file
)

// ranges is what each Range header asks of the ten bytes 0123456789.
var ranges = map[string]string{
	"bytes=0-0": "0", "bytes=0-3": "0123", "bytes=4-6": "456", "bytes=9-9": "9", "bytes=0-9": "0123456789", "bytes=004-06": "456",
	"bytes=0-": "0123456789", "bytes=7-": "789", "bytes=-3": "789", "bytes=-10": "0123456789", "BYTES=1-2": "12",
	// The end may lie past the file's.
	"bytes=8-10": "89", "bytes=8-9223372036854775807": "89", "bytes=8-99999999999999999999": "89", "bytes=-11": "0123456789", "bytes=-99999999999999999999": "0123456789",

	"bytes=10-": none, "bytes=10-10": none, "bytes=11-20": none, "bytes=-0": none, "bytes=-00": none,
	"bytes=9223372036854775807-": none, "bytes=9223372036854775808-": none, "bytes=99999999999999999999-99999999999999999999": none,

	"": whole, "bytes": whole, "bytes=": whole, "bytes=-": whole, "bytes=5": whole, "=0-1": whole, "0-1": whole,
	"bytes=3-2": whole, "bytes=30-20": whole, "bytes=a-": whole, "bytes=1-b": whole, "bytes=-c": whole, "bytes=0x1-2": whole,
	"bytes=+1-2": whole, "bytes=1-+2": whole, "bytes=--2": whole, "bytes=1--2": whole, "bytes=1_0-": whole, "bytes=1.0-": whole, "bytes=٣-": whole,
	"bytes= 1-2": whole, "bytes=1 -2": whole, "bytes=1- 2": whole, "bytes =1-2": whole, "bytes:1-2": whole,
	"bytes=0-1,3-4": whole, "bytes=0-1,": whole, "bytes=,0-1": whole, "bytes=0-,-1": whole,
	"items=0-1": whole, "byte=0-1": whole, "bytess=0-1": whole,
}

// wantRange checks that the answer is exactly the part of data that a Range
// header asks for, with every header (E02-REQ-25, INV-05).
func wantRange(t *testing.T, e *env, link, header, data, want string) {
	t.Helper()
	rec := e.do("GET", "/f/"+link, http.Header{"Range": {header}})
	what := fmt.Sprintf("%q of %d bytes", header, len(data))
	got, code := rec.Body.String(), 206
	switch want {
	case none:
		code = 416
		want = "Requested Range Not Satisfiable\n"
		wantHeaders(t, what, rec, "text/plain; charset=utf-8", "inline", "", "Accept-Ranges", "bytes", "Content-Range", fmt.Sprintf("bytes */%d", len(data)))
	case whole:
		code = 200
		want = data
		wantHeaders(t, what, rec, "video/mp4", "inline", fmt.Sprint(len(data)), "Accept-Ranges", "bytes")
	default:
		first := strings.Index(data, want)
		wantHeaders(t, what, rec, "video/mp4", "inline", fmt.Sprint(len(want)), "Accept-Ranges", "bytes",
			"Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, first+len(want)-1, len(data)))
	}
	if rec.Code != code || got != want {
		t.Errorf("%s: %d %q, want %d %q", what, rec.Code, got, code, want)
	}
	if got := e.lastBytes(t); got != len(want) {
		t.Errorf("%s: %d bytes in the log, want %d", what, got, len(want))
	}
	e.wantClosed(t, what)
	if n := len(e.faults()); n != 0 {
		t.Errorf("%s: a fault in the log: %s", what, &e.log)
	}
}

func TestRanges(t *testing.T) {
	const data = "0123456789"
	e := newEnv(t)
	e.files["media/a.mp4"], e.files["media/empty.mp4"] = data, ""
	link, empty := e.link(t, "media", "a.mp4"), e.link(t, "media", "empty.mp4")
	for header, want := range ranges {
		wantRange(t, e, link, header, data, want)
		if want != whole { // an empty file has no byte to give
			want = none
		}
		wantRange(t, e, empty, header, "", want)
	}
	e.wantNoLink(t, "ranges", link)

	// Whole for any other reason.
	for name, c := range map[string]struct {
		method string
		header http.Header
	}{
		"two headers":    {"GET", http.Header{"Range": {"bytes=0-1", "bytes=0-1"}}},
		"If-Range":       {"GET", http.Header{"Range": {"bytes=0-1"}, "If-Range": {`"x"`}}},
		"a date":         {"GET", http.Header{"Range": {"bytes=0-1"}, "If-Range": {"Tue, 29 Dec 2026 09:00:00 GMT"}}},
		"past, If-Range": {"GET", http.Header{"Range": {"bytes=99-"}, "If-Range": {`"x"`}}},
		"HEAD":           {"HEAD", http.Header{"Range": {"bytes=0-1"}}},
		"HEAD, past":     {"HEAD", http.Header{"Range": {"bytes=99-"}}},
	} {
		rec := e.do(c.method, "/f/"+link, c.header)
		want := data
		if c.method == "HEAD" {
			want = ""
		}
		if rec.Code != 200 || rec.Body.String() != want || e.lastBytes(t) != len(want) {
			t.Errorf("%s: %d %q, %d bytes in the log", name, rec.Code, rec.Body, e.lastBytes(t))
		}
		wantHeaders(t, name, rec, "video/mp4", "inline", "10", "Accept-Ranges", "bytes")
	}

	// A range needs a link as much as the whole file does (INV-03).
	for _, bad := range []string{link[:len(link)-1], "x", e.s.Link} {
		want404(t, "a range with a bad link", e.do("GET", "/f/"+bad, http.Header{"Range": {"bytes=0-1"}}))
	}
	e.clock = e.clock.Add(12 * time.Hour)
	want404(t, "a range after the session", e.do("GET", "/f/"+link, http.Header{"Range": {"bytes=0-1"}}))
}

// TestLongRange: a range longer than the buffer, however the reader gives it.
func TestLongRange(t *testing.T) {
	long := strings.Repeat("0123456789", 30_000)
	for name, read := range map[string]func(io.Reader) io.Reader{
		"plain": func(r io.Reader) io.Reader { return r }, "halves": iotest.HalfReader, "end with data": iotest.DataErrReader,
	} {
		e := newEnv(t)
		e.open = func() *fsroot.Contents { return e.contents(read(strings.NewReader(long)), len(long)) }
		rec := e.do("GET", "/f/"+e.link(t, "media", "a.mp4"), http.Header{"Range": {"bytes=12345-212345"}})
		if rec.Code != 206 || rec.Body.String() != long[12345:212346] || e.lastBytes(t) != 200_001 {
			t.Errorf("%s: %d, %d bytes", name, rec.Code, rec.Body.Len())
		}
		e.wantClosed(t, name)
	}
}

// TestRangeFault: a file that cannot be read at the offset gets the same 404
// as any other, and the log has the cause.
func TestRangeFault(t *testing.T) {
	denied := errors.New("read: input/output error")
	for name, read := range map[string]io.Reader{
		"seek":       iotest.ErrReader(denied),
		"first read": io.MultiReader(strings.NewReader("01234"), iotest.ErrReader(denied)),
		"shrank":     strings.NewReader("01234"),
	} {
		e := newEnv(t)
		e.open = func() *fsroot.Contents { return e.contents(read, 10) }
		link := e.link(t, "media", "secret-name.mp4")
		want404(t, name, e.do("GET", "/f/"+link, http.Header{"Range": {"bytes=5-"}}))
		e.wantClosed(t, name)
		e.wantNoLink(t, name, link)
		if got := e.faults(); len(got) != 1 || !strings.Contains(got[0], `"msg":"linked file could not be read"`) || strings.Contains(e.log.String(), "secret") {
			t.Errorf("%s: log %s", name, &e.log)
		}
	}
}

// FuzzRange: a range that is accepted lies inside the file, and says what the
// header says.
func FuzzRange(f *testing.F) {
	for header := range ranges {
		f.Add(header, int64(10))
		f.Add(header, int64(0))
	}
	f.Add("bytes=1-", int64(1<<63-1))
	f.Add("bytes=-1", int64(1<<63-1))
	f.Fuzz(func(t *testing.T, header string, size int64) {
		if size < 0 {
			return
		}
		s, partial := parseRange([]string{header}, size)
		if s.start < 0 || s.length < 0 || s.start > size || s.length > size-s.start || !partial && s != (span{}) {
			t.Fatalf("%q of %d: %+v, %v", header, size, s, partial)
		}
		if !partial || s.length == 0 {
			return
		}
		// The same bytes, written out in full, are the same range.
		if again, ok := parseRange([]string{fmt.Sprintf("bytes=%d-%d", s.start, s.start+s.length-1)}, size); !ok || again != s {
			t.Errorf("%q of %d: %+v, but written out %+v, %v", header, size, s, again, ok)
		}
	})
}
