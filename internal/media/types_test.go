package media

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// table is file-types.md of the view-media epic, written out: what a file is
// sent as, how, and whether the detailed view shows it as a picture.
var table = map[string]Type{
	"jpg jpeg": {"image/jpeg", "inline", true}, "png": {"image/png", "inline", true}, "gif": {"image/gif", "inline", true},
	"webp": {"image/webp", "inline", true}, "avif": {"image/avif", "inline", true}, "bmp": {"image/bmp", "inline", true},
	"svg":     {"image/svg+xml", "attachment", true},
	"mp4 m4v": {"video/mp4", "inline", false}, "mov": {"video/quicktime", "inline", false}, "webm": {"video/webm", "inline", false},
	"mp3": {"audio/mpeg", "inline", false}, "m4a": {"audio/mp4", "inline", false}, "aac": {"audio/aac", "inline", false},
	"wav": {"audio/wav", "inline", false}, "flac": {"audio/flac", "inline", false}, "ogg oga opus": {"audio/ogg", "inline", false},
	// Text is an attachment until its own route exists, and so is all the rest.
	"txt md rtf log csv tsv json xml yaml yml toml ini conf cfg nfo srt vtt html htm css js sh py go sql": {"application/octet-stream", "attachment", false},
	"pdf mkv heic ts xhtml svgz mhtml swf exe zip jpg~ jpg\n":                                             {"application/octet-stream", "attachment", false},
}

func TestTypeOf(t *testing.T) {
	var listed []string
	for exts, want := range table {
		for ext := range strings.SplitSeq(exts, " ") {
			if want.MediaType != unknown.MediaType {
				listed = append(listed, ext)
			}
			for _, p := range []string{"a." + ext, "A." + strings.ToUpper(ext), "x.jpg/y.svg/a.html." + ext, "." + ext} {
				if got := TypeOf(p); got != want {
					t.Errorf("%q: %+v, want %+v", p, got, want)
				}
			}
		}
	}
	slices.Sort(listed)
	if got := slices.Sorted(maps.Keys(types)); !slices.Equal(got, listed) {
		t.Errorf("the table has %q, want %q", got, listed)
	}
	for _, p := range []string{"", ".", "README", "jpg", "a.", "a.jpg.", "a.jpg ", "a.jpg/b", "a. jpg", "a.jpg\x00"} {
		if got := TypeOf(p); got != unknown {
			t.Errorf("%q: %+v, want an unknown type", p, got)
		}
	}
}
