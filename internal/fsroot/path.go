package fsroot

import (
	"io/fs"
	"strings"
)

// ValidPath reports whether p may name something inside a folder (INV-04). It
// is valid UTF-8, relative and slash-separated, with no NUL, no backslash and
// no empty, "." or ".." element; the folder itself is ".". A path that breaks
// a rule is refused as it came, never cleaned into another one.
//
// Double-encoded forms such as %2e%2e and Unicode look-alikes of ".." are
// ordinary names on Linux, and valid.
func ValidPath(p string) bool {
	return fs.ValidPath(p) && !strings.ContainsAny(p, "\x00\\")
}
