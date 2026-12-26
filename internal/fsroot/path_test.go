package fsroot

import "testing"

func TestValidPath(t *testing.T) {
	for _, p := range []string{".", "a", "a/b", "...", "..a", "a..", " ", "a b/ü", "-", "~", "a\nb", "%2e%2e", "%2e%2e/etc", "．．", "‥", "․․/etc"} {
		if !ValidPath(p) {
			t.Errorf("%q is refused", p)
		}
	}
	for _, p := range badPaths {
		if ValidPath(p) {
			t.Errorf("%q is accepted", p)
		}
	}
}

// badPaths is the attack corpus after HTTP's one decode.
var badPaths = []string{
	"", "/", "//", "/etc", "/etc/passwd", "//etc", "a/", "a//b", "./a", "a/.", "a/./b",
	"..", "../", "../..", "../sibling", "a/..", "a/../b", "a/../../etc/passwd", "../../../../../../etc/passwd",
	"\x00", "a\x00", "a\x00/b", "..\x00", "../etc/passwd\x00.jpg",
	`\`, `..\`, `..\..\etc`, `a\b`, `a\..\b`, `C:\`, `\\server\share`,
	"\xff", "a/\xff", "\xc0\xae\xc0\xae", "\xc0\xae\xc0\xae/etc", "..\xc0\xafetc", "\xe0\x80\xae\xe0\x80\xae/etc", "\xf0\x80\x80\xae/etc",
}
