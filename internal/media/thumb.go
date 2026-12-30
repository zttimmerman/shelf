package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"runtime/debug"
	"time"
)

// The limits of the thumbnail decoding ADR (threat D5). A megabyte is 1,000,000
// bytes, as everywhere in Shelf. If one that refuses files changes, so must the
// format version in package content's key, or the old refusals stay.
const (
	maxMemory = 180_000_000 // estimated, for one decode
	maxFile   = 100_000_000
	maxTime   = 10 * time.Second

	// maxHeaderTime is for reading the header, which can wake a sleeping disk.
	maxHeaderTime = time.Minute

	thumbSide = 512 // the longer side of a thumbnail, in pixels, at most

	// overhead is what a decode takes besides what grows with the image: the
	// decoder's own state, the buffers here and the finished thumbnail.
	overhead = 4_000_000

	// maxHeader bounds what is kept of a JPEG's header. A normal one keeps under
	// 2 kB.
	maxHeader = 1_000_000

	// readSize is the most a decoder gets at once. It is only stopped when it
	// reads, and a few hundred crafted bytes can keep it busy for a while.
	readSize = 512

	// freeAbove is the estimate from which a decode's memory goes back to the
	// system before the next decode. Without that, the next image comes on top
	// of the last one.
	freeAbove = 8_000_000
)

// Failure means that a file has no thumbnail, and will have none until it
// changes. Any other error is not the file's: the disk could not be read or was
// too slow, or the client left.
type Failure struct {
	Why   string // for the log: it holds no name and no contents
	Panic bool   // the decoder panicked
}

func (f *Failure) Error() string { return f.Why }

func refuse(format string, args ...any) error { return &Failure{Why: fmt.Sprintf(format, args...)} }

var (
	errTime = refuse("the decode took over %s", maxTime)

	// These two say nothing about the file, so they are not Failures.
	errSlowDisk   = fmt.Errorf("the disk was too slow: most of the %s for a decode went to reading", maxTime)
	errHeaderTime = fmt.Errorf("the disk was too slow: the image's header took over %s to read", maxHeaderTime)
)

// Thumbnail makes a thumbnail of a JPEG, PNG or GIF file: a new, upright JPEG of
// at most 512 pixels a side, with none of the file's metadata. file is the whole
// file from its start, of the given size. It is told apart by its contents,
// since a photo often has another photo type's extension.
//
// A decode can take up to 180 MB, so the caller runs one at a time.
func Thumbnail(ctx context.Context, file io.Reader, size int64) ([]byte, error) {
	return maker{time.Now, decodeImage}.thumbnail(ctx, file, size)
}

// maker is what only tests change.
type maker struct {
	now    func() time.Time
	decode func(format string, r io.Reader) (image.Image, error)
}

func (m maker) thumbnail(ctx context.Context, file io.Reader, size int64) ([]byte, error) {
	if size > maxFile {
		return nil, refuse("the file is larger than %d bytes", maxFile)
	}
	out, taken, err := m.make(ctx, file, size)
	if taken > freeAbove {
		debug.FreeOSMemory() // the image is garbage now that make has returned
	}
	return out, err
}

// make also returns the estimate of the memory it took, also if it fails or a
// decoder panics.
func (m maker) make(ctx context.Context, file io.Reader, size int64) (out []byte, taken int64, err error) {
	s := &source{ctx: ctx, now: m.now, begun: m.now()}
	s.buf = bufio.NewReaderSize(&disk{io.LimitReader(file, size), s}, 64<<10)
	defer func() {
		if v := recover(); v != nil { // not v itself, which could hold anything
			out, err = nil, &Failure{Why: fmt.Sprintf("the decoder panicked with a %T", v), Panic: true}
		}
		// Why the reading stopped says more than what the decoder made of it.
		if err != nil && s.err != nil {
			err = s.err
		}
		if _, ok := errors.AsType[*Failure](err); err != nil && s.err == nil && !ok {
			err = refuse("%s", err)
		}
	}()

	h, err := readHeader(s.buf)
	if err != nil {
		return nil, 0, err
	}
	need := h.estimate()
	if need > maxMemory {
		return nil, 0, refuse("a decode would take more than %d bytes of memory", maxMemory)
	}
	taken = need
	// The clock starts again here: the first read may have woken a sleeping disk.
	s.begun, s.blocked, s.decoding = m.now(), 0, true
	s.noAdobe = h.format == "jpeg" && len(h.parts) == 3 && !h.rgb
	img, err := m.decode(h.format, io.MultiReader(bytes.NewReader(h.kept), s))
	if err != nil {
		return nil, taken, err
	}
	small, err := shrink(img, s.check)
	if err != nil {
		return nil, taken, err
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, turn(small, h.turn), &jpeg.Options{Quality: 80}); err != nil {
		return nil, taken, err
	}
	return b.Bytes(), taken, nil
}

func decodeImage(format string, r io.Reader) (image.Image, error) {
	switch format {
	case "jpeg":
		return jpeg.Decode(r)
	case "png":
		return png.Decode(r)
	}
	return gif.Decode(r) // the first frame
}

// source gives a decoder the rest of the file, and remembers why it stopped.
type source struct {
	ctx      context.Context
	now      func() time.Time
	decoding bool          // the header has been read
	begun    time.Time     // when the header, or then the decode, began
	blocked  time.Duration // how much of the time since then went to reading the disk
	buf      *bufio.Reader
	err      error

	noAdobe bool   // refuse an Adobe marker that the estimate did not count
	tail    []byte // the end of what was read before
}

// disk is the file under a source's buffer.
type disk struct {
	io.Reader
	s *source
}

func (d *disk) Read(b []byte) (int, error) {
	if err := d.s.check(); err != nil {
		return 0, err
	}
	begun := d.s.now()
	n, err := d.Reader.Read(b)
	d.s.blocked += d.s.now().Sub(begun)
	if err != nil && !errors.Is(err, io.EOF) {
		d.s.err = err
	}
	return n, err
}

// check returns why the work must stop, if it must.
func (s *source) check() error {
	if s.err == nil {
		s.err = s.ctx.Err()
	}
	if s.err != nil {
		return s.err
	}
	switch took := s.now().Sub(s.begun); {
	case !s.decoding && took >= maxHeaderTime:
		s.err = errHeaderTime
	case s.decoding && took >= maxTime && took-s.blocked >= maxTime/2:
		s.err = errTime
	case s.decoding && took >= maxTime:
		s.err = errSlowDisk // a good photo may have better luck later
	}
	return s.err
}

func (s *source) Read(b []byte) (int, error) {
	if err := s.check(); err != nil {
		return 0, err
	}
	n, err := s.buf.Read(b[:min(len(b), readSize)])
	if s.noAdobe {
		s.tail = append(s.tail, b[:n]...)
		if adobeRGB(s.tail) {
			s.err = refuse("the JPEG says after its first scan that it is RGB")
			return 0, s.err
		}
		s.tail = append(s.tail[:0], s.tail[max(0, len(s.tail)-adobeSize+1):]...)
	}
	return n, err
}

// adobeSize is the length of the Adobe marker up to its color transform.
const adobeSize = 16

// adobeRGB reports whether b holds an Adobe marker with no color transform. The
// decoder then makes another image, of 4 bytes a pixel. In a scan's own data
// 0xFF is always followed by 0 or a restart marker, so nothing there looks like
// it.
func adobeRGB(b []byte) bool {
	for {
		i := bytes.Index(b, []byte{0xff, 0xee})
		if i < 0 || len(b)-i < adobeSize {
			return false
		}
		if b = b[i:]; string(b[4:9]) == "Adobe" && b[adobeSize-1] == 0 {
			return true
		}
		b = b[2:]
	}
}

// header is what the start of a file says about its image.
type header struct {
	format        string // "jpeg", "png" or "gif"
	kept          []byte // what the decoder gets before the rest of the file
	width, height int64
	turn          int // the Exif orientation, 1 to 8

	parts       []part // a JPEG's components
	progressive bool   // a JPEG that saves its coefficients between scans
	rgb         bool   // a JPEG that the decoder may turn into an RGBA image
	pixel       int64  // of a PNG: bytes a pixel, in all images the decoder makes
	interlaced  bool   // of a PNG
}

// part is a JPEG component: its ID and its sampling factors.
type part struct {
	id   byte
	h, v int64
}

// readHeader reads as much of the file as the estimate needs. It refuses what
// the decoder would refuse or read in another way.
func readHeader(r *bufio.Reader) (header, error) {
	sig, err := r.Peek(8)
	switch {
	case bytes.HasPrefix(sig, []byte{0xff, 0xd8}):
		return readJPEG(r)
	case string(sig) == "\x89PNG\r\n\x1a\n":
		return readPNG(r)
	case bytes.HasPrefix(sig, []byte("GIF87a")), bytes.HasPrefix(sig, []byte("GIF89a")):
		return readGIF(r)
	case err != nil && !errors.Is(err, io.EOF):
		return header{}, err
	}
	return header{}, refuse("not a JPEG, PNG or GIF image")
}

func readGIF(r io.Reader) (header, error) {
	h := header{format: "gif", kept: make([]byte, 10), turn: 1}
	if _, err := io.ReadFull(r, h.kept); err != nil {
		return header{}, err
	}
	h.width, h.height = int64(binary.LittleEndian.Uint16(h.kept[6:])), int64(binary.LittleEndian.Uint16(h.kept[8:]))
	return h, nil
}

func readPNG(r io.Reader) (header, error) {
	h := header{format: "png", kept: make([]byte, 8+8+13), turn: 1}
	if _, err := io.ReadFull(r, h.kept); err != nil {
		return header{}, err
	}
	// The decoder skips a chunk it does not know, so IHDR could come later with
	// another size.
	b := h.kept[8:]
	if string(b[:8]) != "\x00\x00\x00\x0dIHDR" {
		return header{}, refuse("the PNG does not start with its header")
	}
	h.width, h.height = int64(binary.BigEndian.Uint32(b[8:])), int64(binary.BigEndian.Uint32(b[12:]))
	// A transparent color, which comes later, gives gray and RGB pixels an alpha.
	// So only a palette takes less than four samples a pixel.
	depth, colors := b[16], b[17]
	h.interlaced = b[20] != 0
	h.pixel = 4
	if colors == 3 {
		h.pixel = 1
	}
	if depth == 16 {
		h.pixel *= 2
	}
	if h.interlaced {
		h.pixel *= 2 // each pass is an image of its own, together as large as the whole
	}
	return h, nil
}

// readJPEG reads a JPEG up to its first scan. It keeps only the segments that
// the decoder uses, and the decoder gets those bytes and then the rest of the
// file, so it cannot see anything that was not counted. A second frame header
// after the scan is an error in the decoder.
func readJPEG(r *bufio.Reader) (header, error) {
	h := header{format: "jpeg", kept: []byte{0xff, 0xd8}}
	if _, err := r.Discard(2); err != nil {
		return header{}, err
	}
	for {
		marker, err := nextMarker(r)
		if err != nil {
			return header{}, err
		}
		if marker == 0xda { // start of scan
			if h.parts == nil {
				return header{}, refuse("the JPEG has no frame header")
			}
			h.kept = append(h.kept, 0xff, marker)
			h.turn = max(h.turn, 1)
			return h, nil
		}
		var size [2]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return header{}, err
		}
		n := int(binary.BigEndian.Uint16(size[:])) - 2
		if n < 0 {
			return header{}, refuse("the JPEG has a bad segment length")
		}
		keep := false
		switch {
		case marker >= 0xc0 && marker <= 0xc2, marker == 0xc4, marker == 0xdb, marker == 0xdd, marker == 0xe0, marker == 0xee:
			keep = true // frame, Huffman and quantization tables, restarts, JFIF, Adobe
		case marker == 0xe1 && h.turn == 0: // Exif, the first
		case marker >= 0xe0 && marker <= 0xef, marker == 0xfe:
			if _, err := r.Discard(n); err != nil {
				return header{}, err
			}
			continue
		default:
			return header{}, refuse("the JPEG has a marker that the decoder does not know")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return header{}, err
		}
		if !keep {
			h.turn = orientation(b)
			continue
		}
		if len(h.kept)+n > maxHeader {
			return header{}, refuse("the JPEG's header is too long")
		}
		h.kept = append(append(append(h.kept, 0xff, marker), size[:]...), b...)
		switch {
		case marker <= 0xc2:
			if err := h.frame(b); err != nil {
				return header{}, err
			}
			h.progressive = marker == 0xc2
		case marker == 0xee && adobeRGB(append([]byte{0xff, 0xee, size[0], size[1]}, b...)):
			h.rgb = true
		}
	}
}

// nextMarker finds the next marker as the decoder does. It skips stray bytes,
// and the markers that have no segment.
func nextMarker(r *bufio.Reader) (byte, error) {
	for {
		c, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		if c != 0xff {
			continue
		}
		for c == 0xff {
			if c, err = r.ReadByte(); err != nil {
				return 0, err
			}
		}
		if c == 0xd9 {
			return 0, refuse("the JPEG has no image")
		}
		if c != 0 && (c < 0xd0 || c > 0xd7) {
			return c, nil
		}
	}
}

// frame reads a JPEG's frame header.
func (h *header) frame(b []byte) error {
	if h.parts != nil {
		return refuse("the JPEG has two frame headers")
	}
	if len(b) < 6 || len(b) != 6+3*int(b[5]) || b[5] != 1 && b[5] != 3 && b[5] != 4 {
		return refuse("the JPEG has a bad frame header")
	}
	h.height, h.width = int64(binary.BigEndian.Uint16(b[1:])), int64(binary.BigEndian.Uint16(b[3:]))
	for c := b[6:]; len(c) > 0; c = c[3:] {
		p := part{id: c[0], h: int64(c[1] >> 4), v: int64(c[1] & 15)}
		if p.h < 1 || p.h > 4 || p.v < 1 || p.v > 4 {
			return refuse("the JPEG has a bad sampling factor")
		}
		if b[5] == 1 {
			p.h, p.v = 1, 1 // alone, its factors mean nothing
		}
		h.parts = append(h.parts, p)
	}
	// By their IDs too, whatever a JFIF marker says: a later one could take that
	// back.
	if len(h.parts) == 3 && h.parts[0].id == 'R' && h.parts[1].id == 'G' && h.parts[2].id == 'B' {
		h.rgb = true
	}
	return nil
}

// orientation reads the rotation from an APP1 segment, 1 (upright) to 8. A
// segment that is not Exif gives 0, and one that is but has no good value 1.
func orientation(b []byte) int {
	tiff, ok := bytes.CutPrefix(b, []byte("Exif\x00\x00"))
	if !ok {
		return 0
	}
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(tiff, []byte("II*\x00")):
		order = binary.LittleEndian
	case bytes.HasPrefix(tiff, []byte("MM\x00*")):
		order = binary.BigEndian
	default:
		return 1
	}
	if len(tiff) < 8 {
		return 1
	}
	at := int64(order.Uint32(tiff[4:])) // the first directory
	if at+2 > int64(len(tiff)) {
		return 1
	}
	dir := tiff[at:]
	n := int(order.Uint16(dir))
	for dir = dir[2:]; n > 0 && len(dir) >= 12; n, dir = n-1, dir[12:] {
		const tag, short = 0x0112, 3
		if order.Uint16(dir) != tag {
			continue
		}
		v := int(order.Uint16(dir[8:]))
		if order.Uint16(dir[2:]) != short || order.Uint32(dir[4:]) != 1 || v < 1 || v > 8 {
			return 1
		}
		return v
	}
	return 1
}

// estimate is the most memory that a decode takes, in bytes. It counts every
// image that Go's decoder allocates as if none were freed before the end
// (image/jpeg, image/png and image/gif of Go 1.27).
func (h header) estimate() int64 {
	const tooMuch = 2 * maxMemory
	pixels := h.width * h.height
	if h.width > tooMuch || h.height > tooMuch || pixels > tooMuch {
		return tooMuch
	}
	total := overhead + 4*h.width // a row as RGBA, in shrink
	switch h.format {
	case "gif":
		return total + 2*pixels // an interlaced one is put in order in a copy
	case "png":
		rows := 2 * 8 * h.width // two rows as they are in the file
		if h.interlaced {
			rows = rows * 11 / 4 // for each pass: their widths add up to 2.75 times the image's
		}
		return total + h.pixel*pixels + rows
	}

	// A JPEG's planes are made of whole units, of 8 by 8 samples for each step of
	// the largest sampling factors.
	var maxH, maxV int64
	for _, p := range h.parts {
		maxH, maxV = max(maxH, p.h), max(maxV, p.v)
	}
	units := ((h.width + 8*maxH - 1) / (8 * maxH)) * ((h.height + 8*maxV - 1) / (8 * maxV))
	plane := units * 64 * maxH * maxV
	total += plane
	if len(h.parts) >= 3 {
		total += 2 * plane / h.chroma(maxH, maxV)
	}
	if len(h.parts) == 4 {
		total += units * 64 * h.parts[3].h * h.parts[3].v // black
	}
	if len(h.parts) == 4 || h.rgb {
		total += 4 * pixels // the planes put together, as CMYK or RGBA
	}
	if h.progressive {
		for _, p := range h.parts {
			total += 4 * units * 64 * p.h * p.v
		}
	}
	return total
}

// chroma is how many times smaller than the first plane each color plane is. The
// decoder has six layouts for that, and gives all others full planes.
func (h header) chroma(maxH, maxV int64) int64 {
	y, cb, cr := h.parts[0], h.parts[1], h.parts[2]
	if cb.h != cr.h || cb.v != cr.v || y.h != maxH || y.v != maxV {
		return 1
	}
	switch across, down := maxH/cb.h, maxV/cb.v; [2]int64{across, down} {
	case [2]int64{1, 2}, [2]int64{2, 1}, [2]int64{2, 2}, [2]int64{4, 1}, [2]int64{4, 2}:
		return across * down
	}
	return 1
}

// shrink returns the image at no more than thumbSide pixels a side, never
// enlarged, on white. Each new pixel is the average of the area it covers.
func shrink(img image.Image, check func() error) (*image.RGBA, error) {
	from := img.Bounds()
	w, h := from.Dx(), from.Dy()
	if w == 0 || h == 0 {
		return nil, refuse("the image is empty")
	}
	dw, dh := w, h
	if long := max(w, h); long > thumbSide {
		dw = max(1, (w*thumbSide+long/2)/long)
		dh = max(1, (h*thumbSide+long/2)/long)
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	row := image.NewRGBA(image.Rect(0, 0, w, 1))
	// An image row is dh high and an output row h high, in a unit that makes
	// both whole numbers; the same goes for the columns, in squeeze.
	line, sum := make([]uint64, 3*dw), make([]uint64, 3*dw)
	area := uint64(w) * uint64(h) // #nosec G115 -- both are positive
	pix, filled := out.Pix, 0
	for y := range h {
		if err := check(); err != nil {
			return nil, err
		}
		draw.Draw(row, row.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(row, row.Rect, img, image.Pt(from.Min.X, from.Min.Y+y), draw.Over)
		squeeze(line, row.Pix, w, dw)
		for left := dh; left > 0; {
			n := min(left, h-filled)
			for i, v := range line {
				sum[i] += v * uint64(n) // #nosec G115 -- n is positive
			}
			left, filled = left-n, filled+n
			if filled < h {
				continue
			}
			for i := 0; i < len(sum); i += 3 {
				pix[0] = uint8((sum[i] + area/2) / area)   // #nosec G115 -- an average of bytes
				pix[1] = uint8((sum[i+1] + area/2) / area) // #nosec G115 -- as above
				pix[2] = uint8((sum[i+2] + area/2) / area) // #nosec G115 -- as above
				pix[3] = 0xff
				pix = pix[4:]
			}
			clear(sum)
			filled = 0
		}
	}
	return out, nil
}

// squeeze averages the w RGBA pixels of a row into the dw RGB pixels of line,
// each times w.
func squeeze(line []uint64, row []uint8, w, dw int) {
	clear(line)
	at, filled := line, 0
	for ; len(row) >= 4; row = row[4:] {
		r, g, b := uint64(row[0]), uint64(row[1]), uint64(row[2])
		n := min(dw, w-filled)
		k := uint64(n) // #nosec G115 -- n is positive
		at[0] += r * k
		at[1] += g * k
		at[2] += b * k
		if filled += n; filled < w {
			continue
		}
		at, filled = at[3:], dw-n // the rest of the pixel goes to the next one
		if filled > 0 {
			k = uint64(filled) // #nosec G115 -- filled is positive
			at[0] += r * k
			at[1] += g * k
			at[2] += b * k
		}
	}
}

// turn returns the image upright, given its Exif orientation.
func turn(img *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if orientation >= 5 {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(out.Pix[out.PixOffset(x, y):][:4], img.Pix[img.PixOffset(sx, sy):])
		}
	}
	return out
}
