package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/config"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/viewlink"
)

// TestBrowser drives Chrome over WebDriver (E02-REQ-23, threat I2). It cannot
// start a program (INV-02), so deploy/ci/check-browser.sh starts chromedriver
// and gives its port in SHELF_CHROMEDRIVER_PORT.
//
// Shelf's own handlers run behind TLS on localhost, with the folder
// testdata/view. Each script in the hostile files there marks the page by itself
// if it runs: the title, its frame or the drawing's pixels, which no policy for
// loads can hide. The control for all of them is the same file opened as a page
// without Shelf's headers, where every script must run. HTML in an <img> has no
// control of its own: no browser runs it there, with or without the headers.
func TestBrowser(t *testing.T) {
	text := os.Getenv("SHELF_CHROMEDRIVER_PORT")
	if text == "" {
		t.Skip("needs chromedriver: run deploy/ci/check-browser.sh")
	}
	port, err := strconv.Atoi(text)
	if err != nil {
		t.Fatal(err)
	}
	s := newSite(t)
	b := newBrowser(t, port)

	t.Run("photo from a listing", func(t *testing.T) { testPhoto(t, s, b) })
	t.Run("broken photo", func(t *testing.T) { testBroken(t, s, b) })
	t.Run("broken video and audio", func(t *testing.T) { testUnplayable(t, s, b) })
	t.Run("video plays", func(t *testing.T) { testPlay(t, s, b) })
	t.Run("audio seeks", func(t *testing.T) { testSeek(t, s, b) })
	t.Run("svg styles", func(t *testing.T) { testStyles(t, s, b) })
	t.Run("scripts", func(t *testing.T) { testScripts(t, s, b) })
	t.Run("form", func(t *testing.T) { testForm(t, s, b) })
	t.Run("page policy", func(t *testing.T) { testPolicy(t, s, b) })
}

// site is Shelf on two TLS ports of localhost, and an origin that is neither.
type site struct {
	app, files, other string // origins
	links             *viewlink.Links
	alice             session.Session // for links that no page would mint
	handler           http.Handler    // the files listener's
	log               syncBuffer

	mu         sync.Mutex
	requests   []string            // "app POST /path Origin=x", oldest first
	pages      map[string]testPage // served by the test itself on the files port
	slowScript bool                // the app's own script comes late
}

// testPage is a response that the test makes up.
type testPage struct {
	header http.Header
	body   string
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{pages: map[string]testPage{}}
	backends := map[string]http.Handler{"other": http.NotFoundHandler()}
	var servers []*httptest.Server
	add := func(name string) (origin, port string) {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			s.requests = append(s.requests, fmt.Sprintf("%s %s %s Origin=%s", name, r.Method, r.URL.Path, r.Header.Get("Origin")))
			page, own := s.pages[r.URL.Path]
			slow := s.slowScript && r.URL.Path == "/static/shelf.js"
			s.mu.Unlock()
			switch {
			case slow:
				time.Sleep(time.Second)
			case strings.HasPrefix(r.URL.Path, "/beacon/"):
				w.WriteHeader(http.StatusNoContent) // so that the page stays, and its title with it
				return
			case own && name != "app":
				maps.Copy(w.Header(), page.header)
				_, _ = io.WriteString(w, page.body)
				return
			}
			// As Tailscale Serve does.
			r.Header.Set("Tailscale-User-Login", "alice@example.com")
			backends[name].ServeHTTP(w, r)
		}))
		srv.Config.ErrorLog = log.New(io.Discard, "", 0) // Chrome drops connections as it likes
		_, port, _ = strings.Cut(srv.Listener.Addr().String(), ":")
		servers = append(servers, srv)
		return "https://localhost:" + port, port
	}
	var appPort, filesPort string
	s.app, appPort = add("app")
	s.files, filesPort = add("files")
	s.other, _ = add("other")

	dir, err := filepath.Abs("testdata/view")
	if err != nil {
		t.Fatal(err)
	}
	toml := strings.NewReplacer(`"shelf.example.ts.net"`, `"localhost"`, "files_port = 8443", "files_port = "+filesPort+"\napp_port = "+appPort).
		Replace(fmt.Sprintf(sample, dir))
	cfg, err := config.Parse(strings.NewReader(toml))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppOrigin() != s.app || cfg.FilesOrigin() != s.files {
		t.Fatalf("origins %s and %s, want %s and %s", cfg.AppOrigin(), cfg.FilesOrigin(), s.app, s.files)
	}
	own := t.TempDir()
	roots, problems := fsroot.Open(filepath.Join(own, "shelf.toml"), own, folders(cfg))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	t.Cleanup(func() { _ = roots.Close() })
	sessions := session.NewStore(time.Now)
	s.links = viewlink.New(sessions)
	s.alice = sessions.Create("alice@example.com")
	shelf, err := newServers(cfg, withSong{roots}, func(audit.Entry) error { return nil }, sessions, s.links, reqlog.New(&s.log))
	if err != nil {
		t.Fatal(err)
	}
	backends["app"], backends["files"] = shelf[0].Handler, shelf[1].Handler
	s.handler = shelf[1].Handler
	for _, srv := range servers {
		srv.StartTLS()
		t.Cleanup(srv.Close)
		t.Cleanup(srv.CloseClientConnections)
	}
	return s
}

// withSong adds song.wav to the top of the folder: silence, much larger than
// what a player keeps in memory. It is made here, and not kept in the repo.
type withSong struct{ *fsroot.Roots }

const (
	songSeconds = 20 * 60
	songRate    = 44100 * 4 // bytes a second: two channels of 16 bits
	songSize    = songSeconds*songRate + 44
)

func (w withSong) Open(folder, path string) (*fsroot.Contents, error) {
	if path != "song.wav" {
		return w.Roots.Open(folder, path)
	}
	h := binary.LittleEndian.AppendUint32([]byte("RIFF"), songSize-8)
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1) // PCM
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint32(h, songRate/4)
	h = binary.LittleEndian.AppendUint32(h, songRate)
	h = binary.LittleEndian.AppendUint16(h, 4)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = binary.LittleEndian.AppendUint32(append(h, "data"...), songSize-44)
	return &fsroot.Contents{ReadSeekCloser: unclosed{io.NewSectionReader(song(h), 0, songSize)}, Size: songSize}, nil
}

// song is a header with silence after it.
type song []byte

func (s song) ReadAt(b []byte, at int64) (int, error) {
	clear(b)
	if at < int64(len(s)) {
		copy(b, s[at:])
	}
	return len(b), nil
}

// link is the address of a file on the files port.
func (s *site) link(t *testing.T, name string) string {
	t.Helper()
	link, err := s.links.Mint(s.alice, "media", name)
	if err != nil {
		t.Fatal(err)
	}
	return s.files + viewlink.Prefix + link
}

// serve makes the test answer path on the files port and the other origin.
func (s *site) serve(path, contentType, body string, header http.Header) {
	h := maps.Clone(header)
	if h == nil {
		h = http.Header{}
	}
	h.Set("Content-Type", contentType)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages[path] = testPage{h, body}
}

// seen returns the requests so far that hold text.
func (s *site) seen(text string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.requests {
		if strings.Contains(r, text) {
			out = append(out, r)
		}
	}
	return out
}

func (s *site) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = nil
}

func (s *site) setSlowScript(slow bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slowScript = slow
}

// real returns a file as the files listener sends it: its headers but for the
// three that are the file's own, and its contents.
func (s *site) real(t *testing.T, name string) (http.Header, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(s.link(t, name), s.files), nil))
	if rec.Code != 200 {
		t.Fatalf("%s: %d", name, rec.Code)
	}
	h := rec.Header()
	for _, k := range []string{"Content-Type", "Content-Disposition", "Content-Length"} {
		h.Del(k)
	}
	if h.Get("Content-Security-Policy") == "" {
		t.Fatal("no policy")
	}
	return h, rec.Body.String()
}

// browser is a WebDriver session with Chrome.
type browser struct{ at string }

func newBrowser(t *testing.T, port int) *browser {
	t.Helper()
	args := []string{"--headless=new", "--window-size=1000,800"}
	if os.Getenv("SHELF_CHROME_NO_SANDBOX") != "" { // for a container that has no user namespaces
		args = append(args, "--no-sandbox")
	}
	options := map[string]any{"args": args, "prefs": map[string]any{"download.default_directory": t.TempDir()}}
	if binary := os.Getenv("SHELF_CHROME"); binary != "" {
		options["binary"] = binary
	}
	b := &browser{at: fmt.Sprintf("http://127.0.0.1:%d/session", port)}
	var session struct{ SessionID string }
	b.must(t, http.MethodPost, "", map[string]any{"capabilities": map[string]any{"alwaysMatch": map[string]any{
		"browserName": "chrome", "acceptInsecureCerts": true, "goog:chromeOptions": options,
	}}}, &session)
	b.at += "/" + session.SessionID
	t.Cleanup(func() { _ = b.call(http.MethodDelete, "", nil, nil) }) // the script stops chromedriver anyway
	return b
}

// call sends one WebDriver command and reads its value into out, if not nil.
func (b *browser) call(method, path string, in, out any) error {
	var body io.Reader
	if method == http.MethodPost {
		text, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(text)
	}
	req, err := http.NewRequest(method, b.at+path, body)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var answer struct{ Value json.RawMessage }
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: %.400s", method, path, answer.Value)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(answer.Value, out)
}

func (b *browser) must(t *testing.T, method, path string, in, out any) {
	t.Helper()
	if err := b.call(method, path, in, out); err != nil {
		t.Fatal(err)
	}
}

// open goes to an address and waits until it has loaded.
func (b *browser) open(t *testing.T, address string) {
	t.Helper()
	b.must(t, http.MethodPost, "/url", map[string]any{"url": address}, nil)
}

func (b *browser) get(t *testing.T, what string) string {
	t.Helper()
	var out string
	b.must(t, http.MethodGet, "/"+what, nil, &out)
	return out
}

// run runs a script in the page and reads what it returns into out. With an
// async one, that is what it gives to done.
func (b *browser) run(t *testing.T, out any, script string, args ...any) {
	t.Helper()
	if args == nil {
		args = []any{}
	}
	kind := "/execute/sync"
	if strings.Contains(script, "done(") {
		kind, script = "/execute/async", "const done = arguments[arguments.length - 1];"+script
	}
	b.must(t, http.MethodPost, kind, map[string]any{"script": script, "args": args}, out)
}

// element returns the path of the commands for the first element that matches.
func (b *browser) element(t *testing.T, css string) string {
	t.Helper()
	var found map[string]string
	b.must(t, http.MethodPost, "/element", map[string]any{"using": "css selector", "value": css}, &found)
	for _, id := range found {
		return "/element/" + id
	}
	t.Fatalf("no element %s", css)
	return ""
}

func (b *browser) click(t *testing.T, css string) {
	t.Helper()
	b.must(t, http.MethodPost, b.element(t, css)+"/click", map[string]any{}, nil)
}

// eventually waits up to 10 s for ok.
func eventually(t *testing.T, what string, ok func() bool) bool {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	t.Errorf("never happened: %s", what)
	return false
}

// photoState is what the detailed view shows. Drawn is the width the photo has
// on the page, and Width the one it has in the file.
type photoState struct {
	Path, Src, Back      string
	Complete, Says       bool
	Width, Drawn, Window float64
}

func (b *browser) photo(t *testing.T) (p photoState) {
	t.Helper()
	var text string
	b.run(t, &text, `
		const img = document.querySelector("img.photo"), says = document.getElementById("broken");
		if (!img) return JSON.stringify({Path: location.pathname});
		return JSON.stringify({Path: location.pathname, Src: img.src, Back: document.querySelector("a.up").href,
			Complete: img.complete, Says: says.getClientRects().length > 0,
			Width: img.naturalWidth, Drawn: img.getBoundingClientRect().width, Window: document.documentElement.clientWidth});`)
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// testPhoto opens a photo from a sorted listing, as a user does.
func testPhoto(t *testing.T, s *site, b *browser) {
	b.open(t, s.app+"/browse/media?sort=size&dir=desc")
	b.click(t, `a[href^="/view/media/photo.jpg"]`)
	var p photoState
	eventually(t, "the photo shows", func() bool { p = b.photo(t); return p.Complete && p.Width > 0 })
	if p.Path != "/view/media/photo.jpg" || !strings.HasPrefix(p.Src, s.files+"/f/") || p.Back != s.app+"/browse/media?sort=size&dir=desc" || p.Says {
		t.Errorf("the detailed view: %+v", p)
	}
	if p.Width != 2400 || p.Drawn < 300 || p.Drawn > p.Window {
		t.Errorf("a photo %v wide is drawn %v wide in a window of %v", p.Width, p.Drawn, p.Window)
	}
	b.click(t, "a.up")
	if got := b.get(t, "url"); got != p.Back {
		t.Errorf("the folder link leads to %s", got)
	}
}

// testBroken opens a text file called .jpg (E02-REQ-07).
func testBroken(t *testing.T, s *site, b *browser) {
	for _, slow := range []bool{false, true} { // then the photo fails before the script runs
		s.setSlowScript(slow)
		b.open(t, s.app+"/view/media/broken.jpg")
		eventually(t, fmt.Sprintf("the page says the photo is broken (slow script %v)", slow), func() bool { p := b.photo(t); return p.Says && p.Drawn == 0 })
	}
	s.setSlowScript(false)
}

// playerState is what the detailed view of a video or audio file shows.
type playerState struct {
	Src              string
	Controls, Inline bool
	Says             bool // that the browser cannot play it
	Failed           bool
	Ready            int
	Time, Duration   float64
	Drawn, Window    float64
	Scripts          []string
}

func (b *browser) player(t *testing.T) (p playerState) {
	t.Helper()
	var text string
	b.run(t, &text, `
		const e = document.querySelector(".player"), says = document.getElementById("broken");
		return JSON.stringify({Src: e.src, Controls: e.controls, Inline: e.hasAttribute("playsinline"),
			Says: says.getClientRects().length > 0, Failed: e.error !== null, Ready: e.readyState,
			Time: e.currentTime, Duration: isFinite(e.duration) ? e.duration : 0,
			Drawn: e.getBoundingClientRect().width, Window: document.documentElement.clientWidth,
			Scripts: Array.from(document.scripts, s => s.src)});`)
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// testUnplayable opens text files called .mp4 and .mp3 (E02-REQ-07).
func testUnplayable(t *testing.T, s *site, b *browser) {
	defer s.setSlowScript(false)
	for _, name := range []string{"broken.mp4", "broken.mp3"} {
		for _, slow := range []bool{false, true} { // then the file fails before the script runs
			s.setSlowScript(slow)
			b.open(t, s.app+"/view/media/"+name)
			eventually(t, fmt.Sprintf("the page says that %s is broken (slow script %v)", name, slow), func() bool { p := b.player(t); return p.Says && p.Failed && p.Drawn > 0 })
		}
	}
}

// testPlay plays a small video on its page, with no message (E02-REQ-24).
func testPlay(t *testing.T, s *site, b *browser) {
	b.open(t, s.app+"/view/media/clip.webm")
	b.run(t, nil, `const e = document.querySelector("video.player"); e.muted = true; e.play();`)
	var p playerState
	eventually(t, "the video plays", func() bool { p = b.player(t); return p.Time > 0.3 })
	if !strings.HasPrefix(p.Src, s.files+"/f/") || !p.Controls || !p.Inline || p.Says || p.Failed || p.Drawn > p.Window {
		t.Errorf("the player: %+v", p)
	}
	if !slices.Equal(p.Scripts, []string{s.app + "/static/shelf.js"}) {
		t.Errorf("the page loads the scripts %q", p.Scripts)
	}
}

// testSeek seeks near the end of a large file, for which Shelf sends far less
// than the whole of it (E02-REQ-25).
func testSeek(t *testing.T, s *site, b *browser) {
	b.open(t, s.app+"/")
	s.forget()
	before := len(s.log.String())
	b.open(t, s.app+"/view/media/song.wav")
	eventually(t, "the song's length is known", func() bool { return b.player(t).Duration == songSeconds })
	const to = songSeconds - 5
	b.run(t, nil, `document.querySelector("audio.player").currentTime = arguments[0];`, to)
	var p playerState
	eventually(t, "the song is at its end", func() bool { p = b.player(t); return p.Time == to && p.Ready >= 2 })
	if p.Says || p.Failed || !p.Controls {
		t.Errorf("the player: %+v", p)
	}

	b.open(t, s.app+"/") // ends what is still being sent
	var sent, partial int
	eventually(t, "every request for the song is in the log", func() bool {
		sent, partial = 0, 0
		requests := 0
		for _, l := range logLines(t, s.log.String()[before:]) {
			if l["listener"] != "files" {
				continue
			}
			requests++
			n, _ := l["bytes"].(float64)
			sent += int(n)
			if l["status"] == float64(http.StatusPartialContent) {
				partial++
			}
		}
		return requests == len(s.seen("files GET /f/"))
	})
	t.Logf("%d of the song's %d bytes sent, in %d ranges", sent, songSize, partial)
	if sent == 0 || sent >= songSize || partial == 0 {
		t.Errorf("%d of %d bytes sent, in %d ranges; want fewer than all", sent, songSize, partial)
	}
}

// testStyles records whether an SVG keeps its own styles under the files port's
// policy (review B3). It must draw either way.
func testStyles(t *testing.T, s *site, b *browser) {
	b.open(t, s.app+"/view/media/styled.svg")
	eventually(t, "the drawing shows", func() bool { p := b.photo(t); return p.Complete && p.Width == 300 && !p.Says })
	got := b.thirds(t, "img.photo")
	if got[0] != blue {
		t.Errorf("the drawing's plain part is %v, want blue", got[0])
	}
	green := color.RGBA{0, 255, 0, 255}
	t.Logf("an SVG in an <img> keeps its <style>: %v, its style attributes: %v", got[1] == green, got[2] == green)
}

var (
	blue = color.RGBA{0, 0, 255, 255}
	red  = color.RGBA{255, 0, 0, 255}
)

// thirds returns the colors in the middle of the left, middle and right third of
// an element, from a screenshot.
func (b *browser) thirds(t *testing.T, css string) (out [3]color.RGBA) {
	t.Helper()
	var shot string
	b.must(t, http.MethodGet, b.element(t, css)+"/screenshot", nil, &shot)
	raw, err := base64.StdEncoding.DecodeString(shot)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for i := range out {
		out[i], _ = color.RGBAModel.Convert(img.At(img.Bounds().Dx()*(2*i+1)/6, img.Bounds().Dy()/2)).(color.RGBA)
	}
	return out
}

// frameRan reports whether the script in the page's frame ran. The frame must
// have loaded.
func (b *browser) frameRan(t *testing.T) bool {
	t.Helper()
	b.must(t, http.MethodPost, "/frame", map[string]any{"id": 0}, nil)
	b.element(t, "p")
	var ran []any
	b.must(t, http.MethodPost, "/elements", map[string]any{"using": "css selector", "value": "#ran"}, &ran)
	b.must(t, http.MethodPost, "/frame", map[string]any{"id": nil}, nil)
	return len(ran) > 0
}

// The hostile files, and the scripts in each that mark its title.
var hostile = map[string]struct {
	contentType, title string
	scripts            []string
}{
	"hostile.html": {"text/html; charset=utf-8", "hostile page", []string{"script", "onload", "onerror", "svg-onload"}},
	"hostile.svg":  {"image/svg+xml", "hostile drawing", []string{"script", "onload", "onbegin"}},
}

func testScripts(t *testing.T, s *site, b *browser) {
	b.open(t, s.app+"/")
	home := b.get(t, "url")

	// start forgets what was seen before.
	start := func() {
		t.Helper()
		b.open(t, s.app+"/")
		s.forget()
	}
	// quiet checks that no script marked the page that is open, or left it.
	quiet := func(what, address string) {
		t.Helper()
		time.Sleep(time.Second) // for a script that starts late
		if title := b.get(t, "title"); strings.Contains(title, "ran:") {
			t.Errorf("%s: a script ran: title %q", what, title)
		}
		if got := s.seen("/beacon/"); len(got) > 0 {
			t.Errorf("%s: a script moved the page: %q", what, got)
		}
		if got := b.get(t, "url"); got != address {
			t.Errorf("%s: the browser is at %s, want %s", what, got, address)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(hostile)) {
		h := hostile[name]
		headers, body := s.real(t, name)

		// The control.
		start()
		s.serve("/test/control/"+name, h.contentType, body, nil)
		b.open(t, s.files+"/test/control/"+name)
		for _, script := range h.scripts {
			eventually(t, name+" without the headers runs "+script, func() bool { return strings.Contains(b.get(t, "title"), " ran:"+script) })
		}
		eventually(t, name+" without the headers moves the page", func() bool { return len(s.seen("/beacon/moved")) > 0 })
		if name == "hostile.html" {
			eventually(t, name+" without the headers runs the script in its frame", func() bool { return b.frameRan(t) })
		} else if got := b.thirds(t, "svg"); got != [3]color.RGBA{red, red, red} {
			t.Errorf("%s without the headers: the scripts leave the colors %v, want all red", name, got)
		}

		// Inline, with the headers of a real response.
		s.serve("/test/inline/"+name, h.contentType, body, headers)
		address := s.files + "/test/inline/" + name
		start()
		b.open(t, address)
		quiet(name+" inline", address)
		if title := b.get(t, "title"); title != h.title {
			t.Errorf("%s inline: title %q, want %q", name, title, h.title)
		}
		if name == "hostile.html" {
			if b.frameRan(t) {
				t.Errorf("%s inline: the script in its frame ran", name)
			}
		} else if got := b.thirds(t, "svg"); got != [3]color.RGBA{blue, blue, blue} {
			t.Errorf("%s inline: colors %v, want all blue", name, got)
		}

		// Its own link is a download, so the browser stays where it is.
		start()
		_ = b.call(http.MethodPost, "/url", map[string]any{"url": s.link(t, name)}, nil) // a download can count as a failed load
		if len(s.seen("files GET /f/")) != 1 {
			t.Errorf("%s was not requested", name)
		}
		quiet(name+" opened directly", home)
	}

	address := s.app + "/view/media/hostile.svg"
	start()
	b.open(t, address)
	eventually(t, "the hostile drawing shows", func() bool { p := b.photo(t); return p.Complete && p.Width == 300 && !p.Says })
	quiet("hostile.svg in an <img>", address)
	if got := b.thirds(t, "img.photo"); got != [3]color.RGBA{blue, blue, blue} {
		t.Errorf("hostile.svg in an <img>: colors %v, want all blue", got)
	}

	// hostile.jpg is a link to hostile.html, so Shelf sends the page as a JPEG,
	// inline.
	address = s.link(t, "hostile.jpg")
	start()
	b.open(t, address)
	quiet("hostile.jpg opened directly", address)
	address = s.app + "/view/media/hostile.jpg"
	start()
	b.open(t, address)
	eventually(t, "the page says that hostile.jpg is broken", func() bool { p := b.photo(t); return p.Says && p.Drawn == 0 })
	quiet("hostile.jpg in an <img>", address)
}

// testForm sends a form from a page on the files port to the app. With the
// files headers it must not arrive, or only with Origin: null, which the app
// refuses (review A4, INV-07).
func testForm(t *testing.T, s *site, b *browser) {
	headers, _ := s.real(t, "hostile.html")
	page := `<!DOCTYPE html><title>form</title><p><a href="/beacon/clicked">link</a></p>
<form method="post" action="` + s.app + `/collect"><input name="x" value="1"><button>Send</button></form>`
	s.serve("/test/form/control", "text/html; charset=utf-8", page, nil)
	s.serve("/test/form/inline", "text/html; charset=utf-8", page, headers)

	s.forget()
	b.open(t, s.files+"/test/form/control")
	b.click(t, "button")
	eventually(t, "the form without the headers arrives", func() bool {
		return slices.Equal(s.seen("app POST"), []string{"app POST /collect Origin=" + s.files})
	})

	s.forget()
	b.open(t, s.files+"/test/form/inline")
	b.click(t, "a")
	eventually(t, "a click reaches the page with the headers", func() bool { return len(s.seen("/beacon/clicked")) > 0 })
	b.click(t, "button")
	time.Sleep(time.Second)
	got := s.seen("app POST")
	for _, r := range got {
		if !strings.HasSuffix(r, " Origin=null") {
			t.Errorf("a form from a user's page arrived: %s", r)
		}
	}
	t.Logf("requests from the form with the headers: %q", got)
}

// testPolicy: an app page loads no image from another origin, and no script
// from the files port (INV-06). A page with no policy loads both.
func testPolicy(t *testing.T, s *site, b *browser) {
	s.serve("/test/pixel.svg", "image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`, nil)
	s.serve("/test/script.js", "text/javascript", `window.ranHere = true;`, nil)
	s.serve("/test/plain", "text/html; charset=utf-8", "<!DOCTYPE html><title>plain</title>", nil)
	for _, c := range []struct{ page, want string }{{s.files + "/test/plain", "load"}, {s.app + "/browse/media", "error"}} {
		b.open(t, c.page)
		for name, load := range map[string]struct{ tag, src string }{
			"an image from another origin":   {"img", s.other + "/test/pixel.svg"},
			"a script from the files port":   {"script", s.files + "/test/script.js"},
			"a script from the other origin": {"script", s.other + "/test/script.js"},
		} {
			s.forget()
			var got string
			b.run(t, &got, `
				const e = document.createElement(arguments[0]);
				for (const kind of ["load", "error"]) e.addEventListener(kind, () => done(kind));
				e.src = arguments[1];
				document.body.append(e);`, load.tag, load.src)
			if asked := len(s.seen("/test/")) > 0; got != c.want || asked != (c.want == "load") {
				t.Errorf("%s on %s: %s, requested %v; want %s", name, c.page, got, asked, c.want)
			}
		}
	}
}
