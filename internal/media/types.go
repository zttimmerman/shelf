// Package media knows the types of the files that Shelf shows.
package media

import (
	"path"
	"strings"
)

// The Content-Disposition of a file response.
const (
	Inline     = "inline"
	Attachment = "attachment"
)

// Type is how the files port sends a file, and what the detailed view does with
// it.
type Type struct {
	MediaType   string
	Disposition string
	Picture     bool // the detailed view shows it in an <img>
}

// unknown is every file that is not in the table.
var unknown = Type{MediaType: "application/octet-stream", Disposition: Attachment}

// types is the table in file-types.md of the view-media epic, by extension. An
// <img> ignores the disposition of an SVG; opened by itself, it is a download.
var types = map[string]Type{
	"jpg":  {"image/jpeg", Inline, true},
	"jpeg": {"image/jpeg", Inline, true},
	"png":  {"image/png", Inline, true},
	"gif":  {"image/gif", Inline, true},
	"webp": {"image/webp", Inline, true},
	"avif": {"image/avif", Inline, true},
	"bmp":  {"image/bmp", Inline, true},
	"svg":  {"image/svg+xml", Attachment, true},

	"mp4":  {"video/mp4", Inline, false},
	"m4v":  {"video/mp4", Inline, false},
	"mov":  {"video/quicktime", Inline, false},
	"webm": {"video/webm", Inline, false},
	"mp3":  {"audio/mpeg", Inline, false},
	"m4a":  {"audio/mp4", Inline, false},
	"aac":  {"audio/aac", Inline, false},
	"wav":  {"audio/wav", Inline, false},
	"flac": {"audio/flac", Inline, false},
	"ogg":  {"audio/ogg", Inline, false},
	"oga":  {"audio/ogg", Inline, false},
	"opus": {"audio/ogg", Inline, false},
}

// TypeOf returns the type of the file at p. It goes by the part of the name
// after the last dot, without case, and by nothing else: never by the contents,
// the server's own tables or a guess (INV-05).
func TypeOf(p string) Type {
	if t, ok := types[strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))]; ok {
		return t
	}
	return unknown
}
