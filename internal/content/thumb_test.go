package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/media"
	"github.com/zttimmerman/shelf/internal/viewlink"
)

// cache is a Thumbs in memory.
type cache struct {
	mu   sync.Mutex
	kept map[[32]byte][]byte
	asks int
	off  bool // it keeps nothing
}

func newCache() *cache { return &cache{kept: map[[32]byte][]byte{}} }

func (c *cache) Get(key [32]byte) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asks++
	data, ok := c.kept[key]
	return data, ok
}

func (c *cache) Put(key [32]byte, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.off {
		c.kept[key] = data
	}
}

// maker counts decodes, and answers with make or a thumbnail that names its file.
type maker struct {
	mu      sync.Mutex
	decodes int
	make    func(ctx context.Context) ([]byte, error)
}

func (m *maker) thumbnail(ctx context.Context, file io.Reader, _ int64) ([]byte, error) {
	m.mu.Lock()
	m.decodes++
	m.mu.Unlock()
	if m.make != nil {
		return m.make(ctx)
	}
	b, err := io.ReadAll(file)
	return append([]byte("small "), b...), err
}

func newThumbEnv(t *testing.T) (*env, *maker) {
	t.Helper()
	m := &maker{}
	return newEnvWith(t, func(o *Options) { o.thumbnail = m.thumbnail }), m
}

func (e *env) thumb(link string) *httptest.ResponseRecorder { return e.get(link + "/thumb") }

func wantThumb(t *testing.T, what string, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	if rec.Code != 200 || rec.Body.String() != want {
		t.Errorf("%s: %d %q, want %q", what, rec.Code, rec.Body, want)
	}
	wantHeaders(t, what, rec, "image/jpeg", "inline", fmt.Sprint(len(want)))
}

// TestThumb makes a real one, and refuses what has none (E02-REQ-36).
func TestThumb(t *testing.T) {
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 800, 600)), nil); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	for _, name := range []string{"photo.jpg", "PHOTO.JPEG", "really-a-jpeg.png", "photo.webp", "photo.pdf", "photo"} {
		e.files["media/"+name] = photo.String()
	}
	e.files["media/text.jpg"], e.files["media/cut.jpg"], e.files["media/empty.gif"] = "just some text", photo.String()[:500], ""
	for _, name := range []string{"photo.jpg", "PHOTO.JPEG", "really-a-jpeg.png"} {
		rec := e.thumb(e.link(t, "media", name))
		img, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil || img.Width != 512 || img.Height != 384 {
			t.Errorf("%s: %+v, %v", name, img, err)
		}
		wantThumb(t, name, rec, rec.Body.String())
	}
	if len(e.faults()) != 0 {
		t.Errorf("log: %q", e.faults())
	}
	asks := e.thumbs.asks
	for _, name := range []string{"photo.webp", "photo.pdf", "photo"} {
		want404(t, name, e.thumb(e.link(t, "media", name)))
	}
	if e.thumbs.asks != asks {
		t.Error("the cache was asked for a type that has no thumbnail")
	}
	for i, name := range []string{"text.jpg", "cut.jpg", "empty.gif"} {
		link := e.link(t, "media", name)
		want404(t, name, e.thumb(link))
		e.wantNoLink(t, name, link)
		got := e.faults()
		if len(got) != i+1 || !strings.Contains(got[i], `"level":"INFO","msg":"file has no thumbnail","request_id":"`) || strings.Contains(e.log.String(), name) {
			t.Errorf("%s: log %q", name, got)
		}
	}
	e.wantClosed(t, "thumbnails")
}

// TestThumbOnce: a thumbnail is made once, and so is a failure, until the file
// changes (E02-REQ-41, E02-REQ-42).
func TestThumbOnce(t *testing.T) {
	for _, fails := range []bool{false, true} {
		e, m := newThumbEnv(t)
		changed := time.Unix(1000, 5)
		e.open = func() *fsroot.Contents {
			f := e.contents(strings.NewReader("a photo"), 7)
			f.ModTime = changed
			return f
		}
		if fails {
			m.make = func(context.Context) ([]byte, error) { return nil, &media.Failure{Why: "damaged"} }
		}
		ask := func(decodes int) {
			t.Helper()
			rec := e.thumb(e.link(t, "media", "a.jpg")) // each page has a new link
			if fails {
				want404(t, "a failed one", rec)
			} else {
				wantThumb(t, "a good one", rec, "small a photo")
			}
			if m.decodes != decodes {
				t.Errorf("fails %v: %d decodes, want %d", fails, m.decodes, decodes)
			}
		}
		ask(1)
		ask(1)
		changed = changed.Add(1) // in place, with the same size
		ask(2)
		ask(2)
		e.wantClosed(t, "thumbnails")
	}
}

// TestThumbNotRemembered: a disk that fails, and a client that leaves, say
// nothing about the file (E02-REQ-38, E02-REQ-41).
func TestThumbNotRemembered(t *testing.T) {
	e := newEnv(t)
	e.open = func() *fsroot.Contents {
		return e.contents(iotest.ErrReader(errors.New("read: input/output error")), 10)
	}
	link := e.link(t, "media", "secret-name.jpg")
	want404(t, "a disk error", e.thumb(link))
	if got := e.faults(); len(got) != 1 || !strings.Contains(got[0], `"level":"ERROR","msg":"linked file could not be read","request_id":"`) || !strings.Contains(got[0], "input/output error") || strings.Contains(got[0], "secret") {
		t.Errorf("log %q", got)
	}

	leaving, leave := context.WithCancel(t.Context())
	e2, m := newThumbEnv(t)
	m.make = func(ctx context.Context) ([]byte, error) { leave(); <-ctx.Done(); return nil, ctx.Err() }
	e2.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(leaving, "GET", "/f/"+e2.link(t, "media", "a.jpg")+"/thumb", nil))
	if got := e2.faults(); len(got) != 0 {
		t.Errorf("a client that left is logged: %q", got)
	}
	if len(e.thumbs.kept)+len(e2.thumbs.kept) != 0 {
		t.Error("remembered")
	}
	m.make = nil
	wantThumb(t, "after a client that left", e2.thumb(e2.link(t, "media", "a.jpg")), "small a photo")
}

// TestThumbPanic: a decoder's panic is remembered, and logged as an error with
// no value (E02-REQ-40). One outside the decoder still gives the slot back.
func TestThumbPanic(t *testing.T) {
	e, m := newThumbEnv(t)
	m.make = func(context.Context) ([]byte, error) { return nil, &media.Failure{Why: "it panicked", Panic: true} }
	for range 2 {
		want404(t, "a panic", e.thumb(e.link(t, "media", "a.jpg")))
	}
	if got := e.faults(); len(got) != 1 || !strings.Contains(got[0], `"level":"ERROR","msg":"file has no thumbnail"`) || m.decodes != 1 {
		t.Errorf("%d decodes, log %q", m.decodes, got)
	}
	e.files["media/b.jpg"] = "another"
	m.make = func(context.Context) ([]byte, error) { panic("s3cr3t-m4rker") }
	wantPanic(t, e, "/f/{link}/thumb", e.thumb(e.link(t, "media", "b.jpg")))
	m.make = nil
	wantThumb(t, "after a panic", e.thumb(e.link(t, "media", "b.jpg")), "small another")
}

// TestThumbCacheOff: with a cache that keeps nothing, there are still thumbnails
// (E02-REQ-44).
func TestThumbCacheOff(t *testing.T) {
	e, m := newThumbEnv(t)
	e.thumbs.off = true
	for range 2 {
		wantThumb(t, "no cache", e.thumb(e.link(t, "media", "a.jpg")), "small a photo")
	}
	if m.decodes != 2 {
		t.Errorf("%d decodes, want 2", m.decodes)
	}
}

// TestThumbAccess: an entry in the cache opens nothing by itself (E02-REQ-45,
// threat I1).
func TestThumbAccess(t *testing.T) {
	e, _ := newThumbEnv(t)
	good := e.link(t, "media", "a.jpg")
	wantThumb(t, "the good link", e.thumb(good), "small a photo")
	asks := e.thumbs.asks
	want404(t, "an altered link", e.thumb("B"+good[1:]))
	want404(t, "a link with an encoded character", e.do("GET", fmt.Sprintf("/f/%%%02X%s/thumb", good[0], good[1:]), nil))
	want404(t, "a link to another folder's file of that name", e.thumb(e.link(t, "private", "a.jpg")))
	e.err = errors.New("openat: permission denied")
	want404(t, "a file that cannot be read", e.thumb(good))
	e.err = fsroot.ErrNotFound // as for a link that leads out
	want404(t, "a file that is not there", e.thumb(good))
	e.err = nil
	e.clock = e.clock.Add(2 * time.Hour)
	want404(t, "an ended session", e.thumb(good))
	if e.thumbs.asks != asks {
		t.Error("the cache was asked before the link and the file were checked")
	}
	e.wantNoLink(t, "thumbnails", good)
}

// at asks for a thumbnail in the background.
func (e *env) at(ctx context.Context, link string) <-chan *httptest.ResponseRecorder {
	done := make(chan *httptest.ResponseRecorder, 1)
	r := httptest.NewRequestWithContext(ctx, "GET", "/f/"+link+"/thumb", nil)
	go func() {
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, r)
		done <- rec
	}()
	return done
}

// TestThumbQueue: one decode runs at a time. A client that leaves, waiting or
// not, makes room, and a session that ends while its request waits gets the 404
// (E02-REQ-38, E02-REQ-39, E02-REQ-45).
func TestThumbQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, m := newThumbEnv(t)
		links := map[string]string{}
		for _, n := range []string{"a", "b", "c", "d"} {
			e.files["media/"+n+".jpg"] = n
			links[n] = e.link(t, "media", n+".jpg")
		}
		next := make(chan struct{})
		running := 0
		m.make = func(ctx context.Context) ([]byte, error) {
			if running++; running > 1 {
				t.Error("two decodes at once")
			}
			defer func() { running-- }()
			select {
			case <-next:
				return []byte("made"), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		begin := func(ctx context.Context, name string) <-chan *httptest.ResponseRecorder {
			done := e.at(ctx, links[name])
			synctest.Wait()
			return done
		}
		wantDecodes := func(n int) {
			t.Helper()
			synctest.Wait()
			if m.decodes != n {
				t.Fatalf("%d decodes, want %d", m.decodes, n)
			}
		}

		decoding, leaveDecode := context.WithCancel(t.Context())
		waiting, leaveWait := context.WithCancel(t.Context())
		a := begin(decoding, "a")
		b := begin(waiting, "b")
		c := begin(t.Context(), "c")
		wantDecodes(1)
		leaveWait()
		want404(t, "left while waiting", <-b)
		wantDecodes(1)
		leaveDecode()
		want404(t, "left while decoding", <-a)
		wantDecodes(2)

		// Another for the same file finds what the first one made.
		again := begin(t.Context(), "c")
		next <- struct{}{}
		wantThumb(t, "c", <-c, "made")
		wantThumb(t, "c again", <-again, "made")
		wantDecodes(2)

		a = begin(t.Context(), "a")
		d := begin(t.Context(), "d")
		next <- struct{}{}
		wantThumb(t, "a", <-a, "made")
		e.clock = e.clock.Add(2 * time.Hour)
		next <- struct{}{}
		want404(t, "the session ended while d was made", <-d)
	})
}

// TestThumbLongWait: on a real server, a request that waits longer than the
// server's own limits still gets its thumbnail, or its 404 (E02-REQ-39).
func TestThumbLongWait(t *testing.T) {
	const limit = 200 * time.Millisecond
	var e *env
	decodes := 0 // one runs at a time
	e = newEnvWith(t, func(o *Options) {
		o.WriteLimit = limit
		o.thumbnail = func(_ context.Context, file io.Reader, _ int64) ([]byte, error) {
			decodes++
			time.Sleep(limit * 3 / 2) // so that even the first is late
			switch name, err := io.ReadAll(file); {
			case string(name) == "bad.jpg":
				return nil, &media.Failure{Why: "damaged"}
			case string(name) == "ends.jpg":
				e.clock = e.clock.Add(2 * time.Hour)
				return []byte("made"), err
			default:
				return []byte("made"), err
			}
		}
	})
	links := map[string]string{}
	for _, name := range []string{"0.jpg", "1.jpg", "2.jpg", "bad.jpg", "ends.jpg"} {
		e.files["media/"+name] = name
		links[name] = e.link(t, "media", name)
	}
	s := httptest.NewUnstartedServer(e.h)
	s.Config.ReadTimeout, s.Config.WriteTimeout = limit, limit
	s.Start()
	defer s.Close()
	ask := func(name string, code int, body string) {
		resp, err := http.Get(s.URL + "/f/" + links[name] + "/thumb")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if b, err := io.ReadAll(resp.Body); err != nil || resp.StatusCode != code || string(b) != body {
			t.Errorf("%s: %d %q %v", name, resp.StatusCode, b, err)
		}
	}
	const missing = "404 page not found\n"
	var all sync.WaitGroup
	for _, name := range []string{"0.jpg", "1.jpg", "2.jpg"} {
		all.Go(func() { ask(name, 200, "made") })
	}
	all.Go(func() { ask("bad.jpg", 404, missing) })
	all.Wait()
	ask("ends.jpg", 404, missing) // its session ends while it is made
	if decodes != len(links) {
		t.Errorf("%d decodes, want %d", decodes, len(links))
	}
}

// TestThumbKey: each field counts, and none can take from its neighbor
// (E02-REQ-42).
func TestThumbKey(t *testing.T) {
	at := time.Unix(1_700_000_000, 123)
	seen := map[[32]byte]string{}
	for _, c := range []struct {
		folder, path string
		size         int64
		at           time.Time
	}{
		{"media", "a.jpg", 7, at}, {"medi", "aa.jpg", 7, at}, {"mediaa", ".jpg", 7, at}, {"media/a", ".jpg", 7, at}, {"", "mediaa.jpg", 7, at},
		{"media", "a.jpg", 8, at}, {"media", "a.jpg", 7, at.Add(1)}, {"media", "a.jpg", 7, at.Add(time.Second)}, {"media", "a.jpg", 7, time.Time{}},
		{"media", "a.jpg\x00", 7, at},
	} {
		f := &fsroot.Contents{Size: c.size, ModTime: c.at}
		key, what := thumbKey(viewlink.Target{Folder: c.folder, Path: c.path}, f), fmt.Sprintf("%+v", c)
		if other, ok := seen[key]; ok {
			t.Errorf("%s has the key of %s", what, other)
		}
		if key != thumbKey(viewlink.Target{Folder: c.folder, Path: c.path}, &fsroot.Contents{Size: c.size, ModTime: c.at.UTC()}) {
			t.Errorf("%s: another key the second time", what)
		}
		seen[key] = what
	}
}
