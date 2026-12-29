package web

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// htmxSHA256 is the SHA-256 of htmx 2.0.11 dist/htmx.min.js, from the htmx pin ADR.
const htmxSHA256 = "d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717"

// ownStatic holds the files under static/ that are Shelf's own. Every other one
// is someone else's code and needs its SHA-256 in vendoredStatic (INV-15).
var ownStatic = []string{"static/shelf.css", "static/shelf.js"}

var vendoredStatic = map[string]string{
	"static/htmx.min.js": htmxSHA256,
}

// staticPinProblems names each file under static/ that is neither Shelf's own
// nor the pinned vendored one, and each pinned file that is missing.
func staticPinProblems(fsys fs.FS) ([]string, error) {
	var problems []string
	seen := map[string]bool{}
	err := fs.WalkDir(fsys, "static", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || slices.Contains(ownStatic, name) {
			return err
		}
		seen[name] = true
		want, ok := vendoredStatic[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("web/%s is not Shelf's own and has no pinned SHA-256", name))
			return nil
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != want {
			problems = append(problems, fmt.Sprintf("web/%s does not match its pin:\n expected SHA-256 %s\n   actual SHA-256 %s", name, want, got))
		}
		return nil
	})
	for name := range vendoredStatic {
		if !seen[name] {
			problems = append(problems, fmt.Sprintf("web/%s is pinned but missing", name))
		}
	}
	return problems, err
}

// E01-REQ-45, for every vendored file.
func TestVendoredFilesMatchPins(t *testing.T) {
	problems, err := staticPinProblems(staticFS)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestStaticPinProblems(t *testing.T) {
	htmx, err := staticFS.ReadFile("static/htmx.min.js")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		files fstest.MapFS
		want  string // in the one problem; empty for none
	}{
		"today's files": {fstest.MapFS{"static/htmx.min.js": {Data: htmx}, "static/shelf.js": {}}, ""},
		"no pin":        {fstest.MapFS{"static/htmx.min.js": {Data: htmx}, "static/lib/new.js": {}}, "web/static/lib/new.js is not Shelf's own"},
		"changed":       {fstest.MapFS{"static/htmx.min.js": {Data: append(slices.Clone(htmx), ' ')}}, "web/static/htmx.min.js does not match its pin"},
		"missing":       {fstest.MapFS{"static/shelf.js": {}}, "web/static/htmx.min.js is pinned but missing"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := staticPinProblems(tc.files)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" && len(got) == 0 {
				return
			}
			if tc.want == "" || len(got) != 1 || !strings.Contains(got[0], tc.want) {
				t.Errorf("problems = %q, want one with %q", got, tc.want)
			}
		})
	}
}
