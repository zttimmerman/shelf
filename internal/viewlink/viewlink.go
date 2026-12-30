// Package viewlink makes and checks viewing links, the only proof of access on
// the files port (INV-03, viewing links ADR). It alone knows their format;
// docs/viewing-links.md is the contract.
//
// A link is signed, not encrypted, and it opens a file while its session lasts.
// So no link, nor a part of one, may reach a log line (INV-14).
package viewlink

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/zttimmerman/shelf/internal/session"
)

// Prefix is the path on the files port that a link comes after.
const Prefix = "/f/"

// Thumb comes after a link, for the thumbnail of its file.
const Thumb = "/thumb"

const (
	version = 1
	view    = "view" // the purpose of a link that shows a file

	// maxLink is the longest link, in characters.
	maxLink = 8192
)

// ErrTooLong means that a folder name and path do not fit in a link.
var ErrTooLong = errors.New("the path is too long for a viewing link")

// Target is the file that a link opens. It never goes in a log line: it holds
// the link ID (INV-14).
type Target struct {
	Folder string
	Path   string // as it was minted: check it with fsroot.ValidPath

	linkID string // of the session that minted the link
}

// Links mints and verifies viewing links. It may be used by several goroutines.
type Links struct {
	sessions *session.Store
	key      []byte

	mu   sync.Mutex
	last int64 // the newest link's issue time
}

// New returns Links for the sessions in the store, with a new signing key that
// exists only in memory: a restart ends every link.
func New(sessions *session.Store) *Links {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key) // never fails: crypto/rand stops the program instead
	return &Links{sessions: sessions, key: key}
}

// Mint returns a new link to a file, which works while the session is active.
// The caller has checked that the session's account may view the file. The only
// error is ErrTooLong.
func (l *Links) Mint(s session.Session, folder, path string) (string, error) {
	return l.mint(view, s.Link, l.issue(), folder, path)
}

// issue returns the time, moved on if need be so that no two links share one.
func (l *Links) issue() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = max(time.Now().UnixNano(), l.last+1)
	return l.last
}

func (l *Links) mint(purpose, linkID string, issued int64, folder, path string) (string, error) {
	b := []byte{version}
	for _, text := range []string{purpose, linkID} {
		b = appendText(b, text)
	}
	b = binary.BigEndian.AppendUint64(b, uint64(issued)) // #nosec G115 -- the same 64 bits
	for _, text := range []string{folder, path} {
		if len(text) > math.MaxUint16 {
			return "", ErrTooLong
		}
		b = appendText(b, text)
	}
	b = append(b, l.sign(b)...)
	if base64.RawURLEncoding.EncodedLen(len(b)) > maxLink {
		return "", ErrTooLong
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// appendText puts the length in front, so no two lists of fields give the same
// bytes. The text is at most math.MaxUint16 long.
func appendText(b []byte, text string) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(text))) // #nosec G115 -- mint checks the length
	return append(b, text...)
}

func (l *Links) sign(fields []byte) []byte {
	m := hmac.New(sha256.New, l.key)
	_, _ = m.Write(fields) // never fails
	return m.Sum(nil)
}

// Verify returns the file that a link opens, and counts as activity in the
// session that minted it. It is false unless the link is one that Mint made,
// letter for letter, and that session is active. It reads no field before the
// signature has passed.
func (l *Links) Verify(link string) (Target, bool) {
	if len(link) > maxLink {
		return Target{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(link)
	// Decoding skips line breaks and ignores spare bits in the last character,
	// so several texts give the same bytes. Only one of them is the link.
	if err != nil || base64.RawURLEncoding.EncodeToString(b) != link || len(b) < sha256.Size {
		return Target{}, false
	}
	signed, mac := b[:len(b)-sha256.Size], b[len(b)-sha256.Size:]
	if !hmac.Equal(mac, l.sign(signed)) {
		return Target{}, false
	}
	f, ok := parse(signed)
	if !ok || f.purpose != view || !l.sessions.Activity(f.linkID) {
		return Target{}, false
	}
	f.Target.linkID = f.linkID
	return f.Target, true
}

// Activity counts as activity in the session of a target that Verify returned,
// and reports whether that session is still active. It is for a response that
// goes on for long after its link was checked.
func (l *Links) Activity(t Target) bool { return l.sessions.Activity(t.linkID) }

type fields struct {
	purpose, linkID string
	Target
}

// parse reads the signed bytes. It is false if they are not exactly one
// version 1 link.
func parse(b []byte) (fields, bool) {
	ok := true
	take := func(n int) []byte {
		if len(b) < n {
			ok, b = false, nil
			return make([]byte, n)
		}
		head := b[:n]
		b = b[n:]
		return head
	}
	text := func() string { return string(take(int(binary.BigEndian.Uint16(take(2))))) }

	if take(1)[0] != version {
		return fields{}, false
	}
	var f fields
	f.purpose, f.linkID = text(), text()
	take(8) // the issue time only keeps links apart
	f.Folder, f.Path = text(), text()
	return f, ok && len(b) == 0
}
