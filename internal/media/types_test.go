package media

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// table is file-types.md of the view-media epic, written out: what a file is
// sent as, how, what the detailed view shows it with, and
// whether it has a thumbnail.
var table = map[string]Type{
	"jpg jpeg": {"image/jpeg", "inline", "picture", true}, "png": {"image/png", "inline", "picture", true}, "gif": {"image/gif", "inline", "picture", true},
	"webp": {"image/webp", "inline", "picture", false}, "avif": {"image/avif", "inline", "picture", false}, "bmp": {"image/bmp", "inline", "picture", false},
	"svg":     {"image/svg+xml", "attachment", "picture", false},
	"mp4 m4v": {"video/mp4", "inline", "video", false}, "mov": {"video/quicktime", "inline", "video", false}, "webm": {"video/webm", "inline", "video", false},
	"mp3": {"audio/mpeg", "inline", "audio", false}, "m4a": {"audio/mp4", "inline", "audio", false}, "aac": {"audio/aac", "inline", "audio", false},
	"wav": {"audio/wav", "inline", "audio", false}, "flac": {"audio/flac", "inline", "audio", false}, "ogg oga opus": {"audio/ogg", "inline", "audio", false},
	// Text is an attachment until its own route exists, and so is all the rest.
	"txt md rtf log csv tsv json xml yaml yml toml ini conf cfg nfo srt vtt html htm css js sh py go sql": {"application/octet-stream", "attachment", "", false},
	"pdf mkv heic ts xhtml svgz mhtml swf exe zip jpg~ jpg\n":                                             {"application/octet-stream", "attachment", "", false},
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

func TestPlaceholder(t *testing.T) {
	for name, want := range map[string]string{
		"a.jpg": "picture", "a.webp": "picture", "a.svg": "picture", "a.mp4": "video", "a.mp3": "audio", "a.pdf": "file", "a.mkv": "video", "A.B.MKV": "video", "a.avi": "video", "a.mka": "audio", "a.heic": "picture", "a.ts": "file", "mkv": "file", "a.mkv/b": "file", "a.txt": "file", "README": "file",
	} {
		if got := Placeholder(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	// A placeholder changes nothing about how a file is sent.
	for ext := range kinds {
		if got := TypeOf("a." + ext); got != unknown {
			t.Errorf("%s: %+v, want an unknown type", ext, got)
		}
	}
}
