// Package media knows the types of the files that Shelf shows, and makes the
// thumbnails of images.
package media

import (
	"cmp"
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

// kinds are more extensions that say what a file is, for its placeholder only.
// Shelf cannot show these files, and sends them as unknown ones.
var kinds = map[string]View{
	"mkv": Video, "avi": Video, "wmv": Video, "mpg": Video, "mpeg": Video, "m2ts": Video,
	"vob": Video, "flv": Video, "3gp": Video, "ogv": Video,
	"mka": Audio, "wma": Audio, "aif": Audio, "aiff": Audio,
	"heic": Picture, "heif": Picture, "tif": Picture, "tiff": Picture,
}

// Placeholder is the kind of the picture that a page shows for the file at p
// when it has no thumbnail: a View, or "file". It says nothing about how the
// file is sent.
func Placeholder(p string) string {
	if v := cmp.Or(TypeOf(p).View, kinds[ext(p)]); v != "" {
		return string(v)
	}
	return "file"
}

// ext is the part of the name after the last dot, in lower case.
func ext(p string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(p), ".")) }

// TypeOf returns the type of the file at p. It goes by the part of the name
// after the last dot, without case, and by nothing else: never by the contents,
// the server's own tables or a guess (INV-05).
func TypeOf(p string) Type {
	if t, ok := types[ext(p)]; ok {
		return t
	}
	return unknown
}
