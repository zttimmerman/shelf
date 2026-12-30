// Package media knows the types of the files that Shelf shows, and makes the
// thumbnails of images.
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
	View        View
	Thumbnail   bool // Thumbnail can make one
}

// Placeholder is the kind of the picture that a listing shows for a file of the
// type without a thumbnail: its View, or "file".
func (t Type) Placeholder() string {
	if t.View == "" {
		return "file"
	}
	return string(t.View)
}

// View is how the detailed view shows a type.
type View string

// The ways to show a type. The zero View is none: Shelf cannot show it.
const (
	Picture View = "picture" // in an <img>
	Video   View = "video"   // in the browser's own player
	Audio   View = "audio"   // in the browser's own player
)

// unknown is every file that is not in the table.
var unknown = Type{MediaType: "application/octet-stream", Disposition: Attachment}

// types is the table in file-types.md of the view-media epic, by extension. An
// <img> ignores the disposition of an SVG; opened by itself, it is a download.
var types = map[string]Type{
	"jpg":  {"image/jpeg", Inline, Picture, true},
	"jpeg": {"image/jpeg", Inline, Picture, true},
	"png":  {"image/png", Inline, Picture, true},
	"gif":  {"image/gif", Inline, Picture, true},
	"webp": {"image/webp", Inline, Picture, false},
	"avif": {"image/avif", Inline, Picture, false},
	"bmp":  {"image/bmp", Inline, Picture, false},
	"svg":  {"image/svg+xml", Attachment, Picture, false},

	"mp4":  {"video/mp4", Inline, Video, false},
	"m4v":  {"video/mp4", Inline, Video, false},
	"mov":  {"video/quicktime", Inline, Video, false},
	"webm": {"video/webm", Inline, Video, false},
	"mp3":  {"audio/mpeg", Inline, Audio, false},
	"m4a":  {"audio/mp4", Inline, Audio, false},
	"aac":  {"audio/aac", Inline, Audio, false},
	"wav":  {"audio/wav", Inline, Audio, false},
	"flac": {"audio/flac", Inline, Audio, false},
	"ogg":  {"audio/ogg", Inline, Audio, false},
	"oga":  {"audio/ogg", Inline, Audio, false},
	"opus": {"audio/ogg", Inline, Audio, false},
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
