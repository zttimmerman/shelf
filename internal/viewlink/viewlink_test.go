package viewlink

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/session"
)

type fixture struct {
	*Links
	store *session.Store
	clock time.Time
	s     session.Session
}

func setup() *fixture {
	f := &fixture{clock: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}
	f.store = session.NewStore(func() time.Time { return f.clock })
	f.Links = New(f.store)
	f.s = f.store.Create("alice")
	return f
}

func (f *fixture) link(t testing.TB, folder, path string) string {
	t.Helper()
	link, err := f.Mint(f.s, folder, path)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func decode(t *testing.T, link string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(link)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMintAndVerify(t *testing.T) {
	f := setup()
	for _, x := range [][2]string{
		{"media", "a.jpg"}, {"media", "2024/trip/ünï code.jpg"}, {"", ""}, {"a b/c", "new\nline"},
		// Mint does not judge a path, so whoever opens it must.
		{"media", "../private/x"},
	} {
		want := Target{Folder: x[0], Path: x[1], linkID: f.s.Link}
		link := f.link(t, want.Folder, want.Path)
		if got, ok := f.Verify(link); !ok || got != want {
			t.Errorf("%q: %q, %v", want, got, ok)
		}
		if strings.ContainsAny(link, "/+=%?#. \n") {
			t.Errorf("%q: the link is not plain text in an address: %s", want, link)
		}
	}
}

// TestFormat writes the format of docs/viewing-links.md out byte by byte.
func TestFormat(t *testing.T) {
	f := setup()
	f.s.Link = "ID"
	link, err := f.mint("view", "ID", 0x0102030405060708, "media", "a/b")
	if err != nil {
		t.Fatal(err)
	}
	b := decode(t, link)
	const want = "01" + "0004" + "76696577" + "0002" + "4944" + "0102030405060708" + "0005" + "6d65646961" + "0003" + "612f62"
	if got := hex.EncodeToString(b[:len(b)-sha256.Size]); got != want {
		t.Errorf("signed bytes\n%s, want\n%s", got, want)
	}
	if !bytes.Equal(b[len(b)-sha256.Size:], f.sign(b[:len(b)-sha256.Size])) {
		t.Error("the link does not end with the signature")
	}
}

// TestFieldsHaveOneMeaning: folder a with b/c is not folder a/b with c, and so
// on for every pair of fields (E02-REQ-10).
func TestFieldsHaveOneMeaning(t *testing.T) {
	f := setup()
	seen := map[string][]string{}
	for _, x := range [][]string{
		{"view", "id", "a", "b/c"}, {"view", "id", "a/b", "c"}, {"view", "id", "a/", "b/c"}, {"view", "id", "a", "/b/c"},
		{"view", "id", "ab", "/c"}, {"view", "id", "", "ab/c"}, {"view", "id", "ab/c", ""}, {"view", "ida", "", "b/c"},
		{"viewi", "d", "a", "b/c"}, {"view", "id", "a\x00\x03b/c", ""}, {"view", "id", "a", "b/c\x00\x00"},
	} {
		link, err := f.mint(x[0], x[1], 1, x[2], x[3])
		if err != nil {
			t.Fatal(err)
		}
		b := decode(t, link)
		signed := string(b[:len(b)-sha256.Size])
		if other, ok := seen[signed]; ok {
			t.Errorf("%q and %q have the same signed bytes", x, other)
		}
		seen[signed] = x
	}
}

// TestNoSecretsInLink: a link holds neither the session ID nor the CSRF token,
// as text or as bytes (E02-REQ-10, INV-08).
func TestNoSecretsInLink(t *testing.T) {
	f := setup()
	b := decode(t, f.link(t, "media", "a.jpg"))
	if !bytes.Contains(b, []byte(f.s.Link)) {
		t.Error("the link does not hold the link ID, so this checks nothing")
	}
	for name, secret := range map[string]string{"session ID": f.s.ID, "CSRF token": f.s.CSRF} {
		if bytes.Contains(b, []byte(secret)) || bytes.Contains(b, decode(t, secret)) {
			t.Errorf("the link holds the %s", name)
		}
	}
	if bytes.Contains(b, f.key) {
		t.Error("the link holds the signing key")
	}
}

// TestFreshLinks: two links are never the same (E02-REQ-09).
func TestFreshLinks(t *testing.T) {
	f := setup()
	seen := map[string]bool{}
	for range 1000 {
		link := f.link(t, "media", "a.jpg")
		if seen[link] {
			t.Fatal("the same link twice")
		}
		seen[link] = true
	}
}

func TestBadLinks(t *testing.T) {
	f := setup()
	good := f.link(t, "media", "a.jpg") // 1 + 6 + 45 + 8 + 7 + 7 + 32 = 106 bytes, so its last character has spare bits
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	bad := map[string]string{
		"empty": "", "a word": "x", "only a signature": base64.RawURLEncoding.EncodeToString(f.sign(nil)),
		"added character": good + "A", "added characters": good + "AAAA", "in front": "A" + good, "padding": good + "==",
		"line break at the end": good + "\n", "line break inside": good[:10] + "\r\n" + good[10:], "space": good + " ",
		"standard alphabet": good[:20] + "+/" + good[22:], "percent-encoded": "%" + hex.EncodeToString([]byte(good[:1])) + good[1:],
		"twice": good + good,
	}
	for i := range len(good) {
		c := alphabet[(strings.IndexByte(alphabet, good[i])+1)%64]
		bad["changed character "+good[:i]] = good[:i] + string(c) + good[i+1:]
		bad["cut to "+good[:i]] = good[:i]
		bad["without one character "+good[:i]] = good[:i] + good[i+1:]
	}

	// Another spelling of the same bytes.
	last := strings.IndexByte(alphabet, good[len(good)-1])
	respelled := good[:len(good)-1] + string(alphabet[last|1])
	if respelled == good || !bytes.Equal(decode(t, respelled), decode(t, good)) {
		t.Fatal("the second spelling is not one, so this checks nothing")
	}
	bad["second spelling"] = respelled

	other := setup()
	other.s.Link = f.s.Link
	bad["foreign key"] = other.link(t, "media", "a.jpg")

	// The signature is right in these.
	signed := func(fields []byte) string {
		return base64.RawURLEncoding.EncodeToString(append(slices.Clone(fields), f.sign(fields)...))
	}
	b := decode(t, good)
	fields := b[:len(b)-sha256.Size]
	bad["signed: nothing"] = signed(nil)
	bad["signed: version 0"] = signed(append([]byte{0}, fields[1:]...))
	bad["signed: version 2"] = signed(append([]byte{2}, fields[1:]...))
	bad["signed: a byte left over"] = signed(append(slices.Clone(fields), 0))
	for i := range fields {
		bad["signed: cut to "+hex.EncodeToString(fields[:i])] = signed(fields[:i])
	}
	for _, purpose := range []string{"", "download", "View", "view ", "vie"} {
		link, err := f.mint(purpose, f.s.Link, 1, "media", "a.jpg")
		if err != nil {
			t.Fatal(err)
		}
		bad["signed: purpose "+purpose] = link
	}
	for _, id := range []string{"", "x", f.s.ID, f.s.CSRF} {
		link, err := f.mint("view", id, 1, "media", "a.jpg")
		if err != nil {
			t.Fatal(err)
		}
		bad["signed: link ID "+id] = link
	}

	for name, link := range bad {
		if got, ok := f.Verify(link); ok || got != (Target{}) {
			t.Errorf("%s: accepted, %q", name, got)
		}
	}
	if _, ok := f.Verify(good); !ok {
		t.Error("the good link is refused, so this checks nothing")
	}
}

// TestLongLinks: 8,192 characters are the most (E02-REQ-11).
func TestLongLinks(t *testing.T) {
	f := setup()
	n := 0
	for ; ; n++ {
		link, err := f.Mint(f.s, "media", strings.Repeat("a", 5900+n))
		if err == ErrTooLong {
			break
		}
		if err != nil || len(link) > 8192 {
			t.Fatalf("%d characters, %v", len(link), err)
		}
		if _, ok := f.Verify(link); !ok {
			t.Fatalf("a link of %d characters is refused", len(link))
		}
		if n == 1000 {
			t.Fatal("no limit")
		}
	}
	if n == 0 {
		t.Fatal("the first link is too long already")
	}
	// Mint makes no such link, so sign one here.
	b := decode(t, f.link(t, "media", strings.Repeat("a", 5900+n-1)))
	fields := append(b[:len(b)-sha256.Size:len(b)-sha256.Size], "aaaaaaaa"...)
	at := len(fields) - (5900 + n - 1 + 8) - 2
	fields[at], fields[at+1] = byte((5900+n+7)>>8), byte((5900+n+7)&0xff)
	if x, ok := parse(fields); !ok || len(x.Path) != 5900+n+7 {
		t.Fatal("the long link's fields are not right, so this checks nothing")
	}
	long := base64.RawURLEncoding.EncodeToString(append(fields, f.sign(fields)...))
	if _, ok := f.Verify(long); ok || len(long) <= 8192 {
		t.Errorf("a signed link of %d characters: accepted %v", len(long), ok)
	}
	for _, x := range [][2]string{{strings.Repeat("a", 1<<16), "b"}, {"a", strings.Repeat("b", 1<<16)}, {"a", strings.Repeat("b", 1<<16+1)}} {
		if _, err := f.Mint(f.s, x[0], x[1]); err != ErrTooLong {
			t.Errorf("a field of 64 KiB: %v", err)
		}
	}
}

// TestEndsWithSession: a link works while the session that minted it is active,
// and counts as activity in it (E02-REQ-13, E02-REQ-15).
func TestEndsWithSession(t *testing.T) {
	works := func(f *fixture, link string) bool { _, ok := f.Verify(link); return ok }

	f := setup()
	link := f.link(t, "media", "a.jpg")
	for range 12 * 61 { // every 5 s, past 61 minutes
		f.clock = f.clock.Add(5 * time.Second)
		if !works(f, link) {
			t.Fatalf("ended at %s", f.clock)
		}
	}
	f.clock = f.clock.Add(time.Hour - 1)
	if !works(f, link) {
		t.Error("ended before 60 minutes without activity")
	}
	f.clock = f.clock.Add(time.Hour)
	if works(f, link) {
		t.Error("works after 60 minutes without activity")
	}

	f = setup()
	link = f.link(t, "media", "a.jpg")
	for range 23 {
		f.clock = f.clock.Add(30 * time.Minute)
		if !works(f, link) {
			t.Fatalf("ended at %s", f.clock)
		}
	}
	f.clock = f.clock.Add(30 * time.Minute)
	if works(f, link) {
		t.Error("works after 12 hours")
	}

	f = setup()
	link = f.link(t, "media", "a.jpg")
	next := f.store.Create("alice") // another session of the same login
	f.store.Resume(f.s.ID, "bob")
	if works(f, link) {
		t.Error("works after another login ended the session")
	}
	f.s = next
	if !works(f, f.link(t, "media", "a.jpg")) {
		t.Error("the other session's link does not work")
	}

	// A restart: a new key and no sessions.
	f = setup()
	link = f.link(t, "media", "a.jpg")
	if works(setup(), link) {
		t.Error("works after a restart")
	}
	if f.Links = New(f.store); works(f, link) {
		t.Error("works with a new key")
	}
}

// TestActivity: a verified target keeps its own session alive, up to 12 hours,
// and tells when it has ended (E02-REQ-28, E02-REQ-29).
func TestActivity(t *testing.T) {
	f := setup()
	target, ok := f.Verify(f.link(t, "media", "a.jpg"))
	if !ok {
		t.Fatal("the link is refused")
	}
	if f.Activity(Target{Folder: "media", Path: "a.jpg"}) {
		t.Error("a target that no link gave has an active session")
	}
	begin := f.clock
	for f.clock = begin; f.clock.Sub(begin) < session.AbsoluteLimit; f.clock = f.clock.Add(59 * time.Minute) {
		if !f.Activity(target) {
			t.Fatalf("ended after %s", f.clock.Sub(begin))
		}
	}
	if f.Activity(target) {
		t.Error("active after 12 hours")
	}

	f = setup()
	target, _ = f.Verify(f.link(t, "media", "a.jpg"))
	f.store.Create("alice") // another session of the same login
	f.store.Resume(f.s.ID, "bob")
	if f.Activity(target) {
		t.Error("active after another login ended the session")
	}
}

// TestRefusedLinkIsNoActivity: only an accepted link keeps a session alive.
func TestRefusedLinkIsNoActivity(t *testing.T) {
	f := setup()
	other, err := f.mint("download", f.s.Link, 1, "media", "a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(59 * time.Minute)
	f.Verify(other)
	f.clock = f.clock.Add(time.Minute)
	if f.store.Activity(f.s.Link) {
		t.Error("a refused link kept the session alive")
	}
}

// FuzzVerify: random text never panics, and nothing passes that Mint did not
// make. Signed random bytes test the parser behind the signature.
func FuzzVerify(f *testing.F) {
	x := setup()
	good := x.link(f, "media", "a.jpg")
	raw, err := base64.RawURLEncoding.DecodeString(good)
	if err != nil {
		f.Fatal(err)
	}
	fields := raw[:len(raw)-sha256.Size]
	for _, link := range []string{"", "x", good, good + "\n", good[1:], good + good, strings.Repeat("A", 8193)} {
		f.Add(link, fields)
	}
	for i := range fields {
		f.Add(good[:i], fields[:i])
	}
	f.Add(good, append(slices.Clone(fields), 0))
	f.Add(good, []byte("\x01\xff\xff"))
	f.Fuzz(func(t *testing.T, link string, fields []byte) {
		if got, ok := x.Verify(link); ok && link != good {
			t.Errorf("accepted %q: %q", link, got)
		}
		signed := base64.RawURLEncoding.EncodeToString(append(slices.Clone(fields), x.sign(fields)...))
		got, ok := x.Verify(signed)
		if !ok {
			return
		}
		// What is accepted has exactly one form: minting it again gives the same
		// bytes but for the issue time.
		at := 1 + 2 + len(view) + 2 + len(x.s.Link)
		issued := int64(0)
		for _, c := range fields[at : at+8] {
			issued = issued<<8 | int64(c)
		}
		if again, err := x.mint(view, x.s.Link, issued, got.Folder, got.Path); err != nil || again != signed {
			t.Errorf("accepted %x as %q, which mints %q", fields, got, again)
		}
	})
}
