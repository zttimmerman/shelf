package media

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"maps"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// cut keeps the lowest bits of a number.
func cut[T byte | uint16 | uint32](n int) T { return T(n) } // #nosec G115 -- on purpose

// segment is a JPEG segment.
func segment(marker byte, body ...byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, marker}, cut[uint16](len(body)+2)), body...)
}

// crafted is a gray JPEG image in as few bytes as it takes, after the ADR's
// crafted files: every block is one or two bits.
type crafted struct {
	w, h        int
	parts       []part
	progressive bool
	scans       int    // of a progressive one, besides the first of each component
	extra       []byte // segments before the frame header
	late        []byte // segments after the first scan
	colors      []int  // each component's distance from gray, 256 to 511 or less than -255; or none
}

func (c crafted) bytes() []byte {
	sof := byte(0xc0)
	if c.progressive {
		sof = 0xc2
	}
	maxH, maxV := int64(1), int64(1)
	body := []byte{8, cut[byte](c.h >> 8), cut[byte](c.h), cut[byte](c.w >> 8), cut[byte](c.w), cut[byte](len(c.parts))}
	for _, p := range c.parts {
		body = append(body, p.id, cut[byte](int(p.h<<4|p.v)), 0)
		maxH, maxV = max(maxH, p.h), max(maxV, p.v)
	}
	out := append([]byte{0xff, 0xd8}, c.extra...)
	out = append(out, segment(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)...)
	// Two DC codes: a value that does not change, and one that changes by 9 bits.
	// Two AC codes: the end of a
	// block, and the end of up to 32,767 blocks.
	counts := func(n ...byte) []byte { return append(n, make([]byte, 16-len(n))...) }
	out = append(out, segment(0xc4, append(append([]byte{0x00}, counts(1, 1)...), 0, 9)...)...)
	out = append(out, segment(0xc4, append(append([]byte{0x10}, counts(1, 1)...), 0, 0xe0)...)...)
	out = append(out, segment(sof, body...)...)

	units := (int64(c.w)/(8*maxH) + 1) * (int64(c.h)/(8*maxV) + 1)
	scan := func(p part, from, to byte, data []byte) {
		out = append(out, segment(0xda, 1, p.id, 0, from, to, 0)...)
		out = append(out, data...)
	}
	for i, p := range c.parts {
		last, data := byte(63), make([]byte, units*p.h*p.v/4+3)
		if c.progressive {
			last, data = 0, make([]byte, units*p.h*p.v/8+3)
		}
		if c.colors != nil { // the first block changes the value, and the others keep it
			v := c.colors[i]
			if v < 0 {
				v += 511
			}
			binary.BigEndian.PutUint16(data, cut[uint16](1<<15|v<<5))
		}
		scan(p, 0, last, data)
		if i == 0 {
			out = append(out, c.late...)
		}
	}
	for i := range c.scans {
		p := c.parts[i%len(c.parts)]
		scan(p, 1, 63, bytes.Repeat([]byte{0xbf, 0xff, 0x00}, int(units*p.h*p.v/32767)+1))
	}
	return append(out, 0xff, 0xd9)
}

var (
	gray    = []part{{1, 1, 1}}
	yuv420  = []part{{1, 2, 2}, {2, 1, 1}, {3, 1, 1}}
	yuv444  = []part{{1, 1, 1}, {2, 1, 1}, {3, 1, 1}}
	adobe   = segment(0xee, []byte("Adobe\x00\x64\x00\x00\x00\x00\x00")...)
	jfif    = segment(0xe0, []byte("JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")...)
	rgbJPEG = []part{{'R', 1, 1}, {'G', 1, 1}, {'B', 1, 1}}
)

// rawPNG is a PNG of zeros.
func rawPNG(w, h int, depth, colors, interlace byte, transparent []byte) []byte {
	var out []byte
	chunk := func(name string, body []byte) {
		out = binary.BigEndian.AppendUint32(out, cut[uint32](len(body)))
		at := len(out)
		out = append(append(out, name...), body...)
		out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[at:]))
	}
	out = append(out, "\x89PNG\r\n\x1a\n"...)
	b := binary.BigEndian.AppendUint32(nil, cut[uint32](w))
	b = binary.BigEndian.AppendUint32(b, cut[uint32](h))
	chunk("IHDR", append(b, depth, colors, 0, 0, interlace))
	if colors == 3 {
		chunk("PLTE", make([]byte, 3<<min(depth, 8)))
	}
	if transparent != nil {
		chunk("tRNS", transparent)
	}
	bits := int(depth) * map[byte]int{0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[colors]
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	pass := func(w, h int) {
		for range h {
			if w > 0 {
				_, _ = zw.Write(make([]byte, 1+(w*bits+7)/8))
			}
		}
	}
	if interlace == 0 {
		pass(w, h)
	} else {
		for _, p := range [][4]int{{8, 8, 0, 0}, {8, 8, 4, 0}, {4, 8, 0, 4}, {4, 4, 2, 0}, {2, 4, 0, 2}, {2, 2, 1, 0}, {1, 2, 0, 1}} {
			pass((w-p[2]+p[0]-1)/p[0], (h-p[3]+p[1]-1)/p[1])
		}
	}
	_ = zw.Close()
	chunk("IDAT", z.Bytes())
	chunk("IEND", nil)
	return out
}

func gifOf(t testing.TB, w, h int, interlaced bool) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, image.NewPaletted(image.Rect(0, 0, w, h), palette.Plan9), nil); err != nil {
		t.Fatal(err)
	}
	out := b.Bytes()
	if interlaced {
		// The image descriptor: 0x2c, left and top 0, then the size.
		i := bytes.Index(out, []byte{0x2c, 0, 0, 0, 0, cut[byte](w), cut[byte](w >> 8), cut[byte](h), cut[byte](h >> 8)})
		out[i+9] |= 0x40
	}
	return out
}

func thumbOf(t *testing.T, file []byte) (image.Image, []byte) {
	t.Helper()
	b, err := Thumbnail(t.Context(), bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img, b
}

func near(c color.Color, want color.RGBA) bool {
	r, g, b, _ := c.RGBA()
	off := func(a uint32, b uint8) bool { d := int(a>>8) - int(b); return d > 24 || d < -24 }
	return !off(r, want.R) && !off(g, want.G) && !off(b, want.B)
}

var (
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 255, 0, 255}
	blue  = color.RGBA{0, 0, 255, 255}
	white = color.RGBA{255, 255, 255, 255}
	black = color.RGBA{0, 0, 0, 255}
)

// exif is an APP1 segment with a rotation, and with a location and a camera to
// look for afterwards.
func exif(order binary.AppendByteOrder, orientation uint16) []byte {
	b := []byte("Exif\x00\x00II*\x00")
	if order.String() == "BigEndian" {
		b = []byte("Exif\x00\x00MM\x00*")
	}
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, 2)
	entry := func(tag, kind uint16, n uint32, value ...byte) {
		b = order.AppendUint16(b, tag)
		b = order.AppendUint16(b, kind)
		b = order.AppendUint32(b, n)
		b = append(b, value...)
	}
	entry(0x010f, 2, 4, []byte("Cam\x00")...)
	entry(0x0112, 3, 1, append(order.AppendUint16(nil, orientation), 0, 0)...)
	return segment(0xe1, append(b, "\x00\x00\x00\x00GPS 51.5007 N"...)...)
}

// corners is an image whose upright form has red, green, blue and white corners,
// clockwise from the top left, stored with the given rotation.
func corners(w, h, orientation int) image.Image {
	at := func(x, y int) color.RGBA { // upright, x and y from 0 to 1
		return [2][2]color.RGBA{{red, green}, {white, blue}}[y][x]
	}
	sw, sh := w, h
	if orientation >= 5 {
		sw, sh = h, w
	}
	img := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for y := range sh {
		for x := range sw {
			// Where the first row and column are to be seen, from the Exif standard.
			c, r := x*2/sw, y*2/sh
			img.SetRGBA(x, y, map[int]color.RGBA{
				1: at(c, r), 2: at(1-c, r), 3: at(1-c, 1-r), 4: at(c, 1-r),
				5: at(r, c), 6: at(1-r, c), 7: at(1-r, 1-c), 8: at(r, 1-c),
			}[orientation])
		}
	}
	return img
}

// TestUpright: each Exif value gives an upright thumbnail, with no metadata
// (E02-REQ-36).
func TestUpright(t *testing.T) {
	for orientation := range 11 {
		for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
			stored := orientation
			if orientation < 1 || orientation > 8 {
				stored = 1 // a bad value counts as upright
			}
			var b bytes.Buffer
			if err := jpeg.Encode(&b, corners(1200, 800, stored), nil); err != nil {
				t.Fatal(err)
			}
			xmp := segment(0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00 GPS")...)
			comment := segment(0xfe, []byte("GPS")...)
			file := bytes.Join([][]byte{{0xff, 0xd8}, xmp, exif(order, uint16(orientation)), comment, b.Bytes()[2:]}, nil)
			img, out := thumbOf(t, file)
			if img.Bounds() != image.Rect(0, 0, 512, 341) {
				t.Fatalf("orientation %d: %v", orientation, img.Bounds())
			}
			for _, c := range []struct {
				x, y int
				want color.RGBA
			}{{50, 50, red}, {460, 50, green}, {460, 290, blue}, {50, 290, white}} {
				if got := img.At(c.x, c.y); !near(got, c.want) {
					t.Errorf("orientation %d, %s: %v at %d, %d, want %v", orientation, order, got, c.x, c.y, c.want)
				}
			}
			wantClean(t, out)
		}
	}
}

// wantClean checks that a JPEG has only the segments that the image needs.
func wantClean(t *testing.T, b []byte) {
	t.Helper()
	if bytes.Contains(b, []byte("Exif")) || bytes.Contains(b, []byte("GPS")) || bytes.Contains(b, []byte("Cam")) {
		t.Error("the thumbnail holds metadata")
	}
	for at := 2; at+4 < len(b); at += 2 + int(binary.BigEndian.Uint16(b[at+2:])) {
		switch b[at+1] {
		case 0xda:
			return
		case 0xc0, 0xc4, 0xdb:
		default:
			t.Errorf("the thumbnail has a segment %#x", b[at+1])
		}
	}
	t.Error("no scan")
}

func TestBadOrientation(t *testing.T) {
	good := exif(binary.LittleEndian, 6)[4:]
	if got := orientation(good); got != 6 {
		t.Fatalf("%d, so this checks nothing", got)
	}
	change := func(at int, v ...byte) []byte {
		b := bytes.Clone(good)
		copy(b[at:], v)
		return b
	}
	for name, c := range map[string]struct {
		b    []byte
		want int
	}{
		"not Exif": {[]byte("http://ns.adobe.com/xap/1.0/\x00"), 0}, "empty": {nil, 0},
		"no TIFF": {good[:6], 1}, "bad byte order": {change(6, 'X'), 1}, "cut header": {good[:12], 1},
		"directory far away": {change(10, 0xff, 0xff, 0xff, 0xff), 1}, "directory past the end": {change(10, cut[byte](len(good)-6)), 1},
		"cut directory": {good[:30], 1}, "many entries": {append(change(14, 0xff, 0xff)[:28], 1), 1},
		"another type": {change(30, 4), 1}, "two values": {change(32, 2), 1},
	} {
		if got := orientation(c.b); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// TestFormats: every kind of pixel gives the right colors, at the right size.
// Transparent ones become white, and nothing is enlarged.
func TestFormats(t *testing.T) {
	half := func(img interface {
		image.Image
		Set(x, y int, c color.Color)
	}, left, right color.Color) image.Image {
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if x < (b.Min.X+b.Max.X)/2 {
					img.Set(x, y, left)
				} else {
					img.Set(x, y, right)
				}
			}
		}
		return img
	}
	asPNG := func(img image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	asJPEG := func(img image.Image) []byte {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	r := image.Rect(0, 0, 100, 40)
	clearBlue := color.NRGBA{0, 0, 255, 0}
	var g, frames bytes.Buffer
	if err := gif.Encode(&g, half(image.NewPaletted(r, color.Palette{red, color.RGBA{}}), red, color.RGBA{}), nil); err != nil {
		t.Fatal(err)
	}
	first := half(image.NewPaletted(r, color.Palette{red, green}), red, green).(*image.Paletted)
	second := half(image.NewPaletted(r, color.Palette{blue}), blue, blue).(*image.Paletted)
	if err := gif.EncodeAll(&frames, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{1, 1}}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		file        []byte
		left, right color.RGBA
	}{
		"RGBA":           {asPNG(half(image.NewRGBA(r), red, green)), red, green},
		"NRGBA":          {asPNG(half(image.NewNRGBA(r), red, clearBlue)), red, white},
		"NRGBA64":        {asPNG(half(image.NewNRGBA64(r), red, clearBlue)), red, white},
		"RGBA64":         {asPNG(half(image.NewRGBA64(r), red, green)), red, green},
		"gray PNG":       {asPNG(half(image.NewGray(r), white, black)), white, black},
		"16-bit gray":    {asPNG(half(image.NewGray16(r), white, black)), white, black},
		"paletted":       {asPNG(half(image.NewPaletted(r, color.Palette{red, blue}), red, blue)), red, blue},
		"JPEG":           {asJPEG(half(image.NewRGBA(r), red, blue)), red, blue},
		"gray JPEG":      {asJPEG(half(image.NewGray(r), white, black)), white, black},
		"GIF":            {g.Bytes(), red, white},
		"animated GIF":   {frames.Bytes(), red, green},
		"stray JPEG end": {append(asJPEG(half(image.NewRGBA(r), red, blue)), "trailing"...), red, blue},
	} {
		img, out := thumbOf(t, c.file)
		if img.Bounds() != r {
			t.Errorf("%s: %v, want it as it is", name, img.Bounds())
		}
		if !near(img.At(20, 20), c.left) || !near(img.At(80, 20), c.right) {
			t.Errorf("%s: %v and %v, want %v and %v", name, img.At(20, 20), img.At(80, 20), c.left, c.right)
		}
		wantClean(t, out)
	}
}

func TestSizes(t *testing.T) {
	for _, c := range [][4]int{{512, 512, 512, 512}, {513, 513, 512, 512}, {513, 1, 512, 1}, {1, 1, 1, 1}, {3000, 2, 512, 1}, {2, 3000, 1, 512}, {600, 400, 512, 341}, {1000, 2000, 256, 512}} {
		img, _ := thumbOf(t, rawPNG(c[0], c[1], 8, 2, 0, nil))
		if img.Bounds() != image.Rect(0, 0, c[2], c[3]) {
			t.Errorf("%d by %d gives %v, want %d by %d", c[0], c[1], img.Bounds(), c[2], c[3])
		}
		if !near(img.At(0, 0), black) || !near(img.At(c[2]-1, c[3]-1), black) {
			t.Errorf("%d by %d: a black image is %v and %v at its corners", c[0], c[1], img.At(0, 0), img.At(c[2]-1, c[3]-1))
		}
	}
	// Stripes of one pixel average to gray, also where the sizes do not divide.
	img := image.NewGray(image.Rect(0, 0, 700, 700))
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 2 * 255)
	}
	small, err := shrink(img, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(small.Pix); i += 4 {
		if v := small.Pix[i]; v < 60 || v > 195 {
			t.Fatalf("pixel %d is %d", i/4, v)
		}
	}
}

// watched is a maker that notes whether it decoded.
func watched(decoded *bool) maker {
	return maker{time.Now, func(format string, r io.Reader) (image.Image, error) { *decoded = true; return decodeImage(format, r) }}
}

func wantFailure(t *testing.T, name string, err error) {
	t.Helper()
	if f, ok := errors.AsType[*Failure](err); !ok || f.Panic {
		t.Errorf("%s: %v, want a failure of the file", name, err)
	}
}

// TestRefused: these never reach a decoder, and nothing of their size is
// allocated (E02-REQ-37, threat D5).
func TestRefused(t *testing.T) {
	huge := func(progressive bool, parts []part) []byte {
		// Only the header: a scan of that size would take the test itself memory.
		b := crafted{w: 8, h: 8, parts: parts, progressive: progressive}.bytes()
		i := bytes.Index(b, []byte{8, 0, 8, 0, 8, cut[byte](len(parts))})
		copy(b[i+1:], "\xff\xff\xff\xff")
		return b
	}
	bigGIF := gifOf(t, 8, 8, false)
	copy(bigGIF[6:], "\xff\xff\xff\xff")
	reordered := rawPNG(8, 8, 8, 2, 0, nil)
	reordered = append(append(bytes.Clone(reordered[:8]), "\x00\x00\x00\x00junk\xd8\x7f\x5a\x1c"...), reordered[8:]...)
	for name, file := range map[string][]byte{
		"65,535 squared":                      huge(false, yuv420),
		"65,535 squared, gray":                huge(false, gray),
		"65,535 squared, progressive":         huge(true, yuv420),
		"81 MP progressive with 1,000 scans":  crafted{w: 9000, h: 9000, parts: yuv420, progressive: true, scans: 1000}.bytes(),
		"256 MP progressive":                  crafted{w: 16000, h: 16000, parts: yuv420, progressive: true}.bytes(),
		"144 MP PNG":                          rawPNG(12000, 12000, 8, 2, 0, nil),
		"GIF, 65,535 squared":                 bigGIF,
		"PNG, 2^31 squared":                   append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x7f\xff\xff\xff\x7f\xff\xff\xff\x10\x06\x00\x00\x01"), make([]byte, 100)...),
		"PNG, 2^32 wide":                      append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\xff\xff\xff\xff\xff\xff\xff\xff\x10\x06\x00\x00\x01"), make([]byte, 100)...),
		"PNG with a chunk before its header":  reordered,
		"text":                                []byte(strings.Repeat("just some text\n", 100)),
		"empty":                               nil,
		"one byte":                            {0xff},
		"JPEG with no frame":                  append([]byte{0xff, 0xd8}, segment(0xda, 1, 1, 0, 0, 63, 0)...),
		"JPEG that ends":                      {0xff, 0xd8, 0xff, 0xd9},
		"JPEG with a second frame":            crafted{w: 8, h: 8, parts: gray, extra: segment(0xc0, 8, 0, 8, 0, 8, 1, 1, 0x11, 0)}.bytes(),
		"JPEG with a sampling factor of zero": crafted{w: 8, h: 8, parts: []part{{1, 0, 1}}}.bytes(),
		"JPEG with an endless header":         append([]byte{0xff, 0xd8}, bytes.Repeat(segment(0xc4, make([]byte, 60_000)...), 20)...),
	} {
		decoded := false
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := watched(&decoded).thumbnail(t.Context(), bytes.NewReader(file), int64(len(file)))
		runtime.ReadMemStats(&after)
		wantFailure(t, name, err)
		if decoded {
			t.Errorf("%s: it was decoded", name)
		}
		if n := after.TotalAlloc - before.TotalAlloc; n > 10_000_000 {
			t.Errorf("%s: %d bytes allocated", name, n)
		}
	}

	_, err := Thumbnail(t.Context(), iotest.ErrReader(errors.New("it was read")), maxFile+1)
	wantFailure(t, "a file over 300 MB", err)
}

// TestLargeScans: the limits allow the author's large scans, whose sizes these
// are (E02-REQ-37).
func TestLargeScans(t *testing.T) {
	for name, h := range map[string]header{
		"110 MP PNG":                        {format: "png", width: 12871, height: 8600, pixel: 4},
		"22 MP progressive JPEG, all color": {format: "jpeg", width: 6317, height: 3511, parts: yuv444, progressive: true},
	} {
		if n := h.estimate(); n > maxMemory || n < maxMemory/2 {
			t.Errorf("%s: an estimate of %d, want one that is allowed, and large", name, n)
		}
	}
	if size := int64(270_379_209); size > maxFile {
		t.Error("a file of 270 MB is refused")
	}
}

// TestDamaged: the decoder gives up on these.
func TestDamaged(t *testing.T) {
	photo := crafted{w: 64, h: 64, parts: yuv420}.bytes()
	noColors := gifOf(t, 8, 8, false)
	for name, file := range map[string][]byte{
		"cut JPEG": photo[:len(photo)-20], "cut PNG": rawPNG(64, 64, 8, 2, 0, nil)[:60], "cut GIF": noColors[:len(noColors)-10],
		"JPEG of no size": crafted{parts: gray}.bytes(),
	} {
		_, err := Thumbnail(t.Context(), bytes.NewReader(file), int64(len(file)))
		wantFailure(t, name, err)
	}
}

// TestLateAdobe: after the first scan, this marker would make the decoder
// allocate an image that the estimate did not count.
func TestLateAdobe(t *testing.T) {
	plain := crafted{w: 640, h: 640, parts: yuv444}
	late := plain
	for pad := range 520 { // so that the marker falls across two reads
		late.late = append(segment(0xfe, make([]byte, pad)...), adobe...)
		if _, err := Thumbnail(t.Context(), bytes.NewReader(late.bytes()), 1<<20); err == nil || !strings.Contains(err.Error(), "after its first scan") {
			t.Fatalf("a late Adobe marker after %d bytes: %v", pad, err)
		}
	}
	plain.extra = adobe // counted
	thumbOf(t, plain.bytes())
	plain.extra, plain.late = nil, segment(0xee, []byte("Adobe\x00\x64\x00\x00\x00\x00\x01")...) // YCbCr, as without it
	thumbOf(t, plain.bytes())
}

// layouts are JPEG components of every kind that the decoder treats apart.
var layouts = map[string][]part{
	"gray": gray, "gray with odd factors": {{1, 2, 4}}, "4:2:0": yuv420, "4:4:4": yuv444, "RGB": rgbJPEG,
	"4:2:2": {{1, 2, 1}, {2, 1, 1}, {3, 1, 1}}, "4:4:0": {{1, 1, 2}, {2, 1, 1}, {3, 1, 1}},
	"4:1:1": {{1, 4, 1}, {2, 1, 1}, {3, 1, 1}}, "4:1:0": {{1, 4, 2}, {2, 1, 1}, {3, 1, 1}},
	"1 by 4":          {{1, 1, 4}, {2, 1, 1}, {3, 1, 1}},
	"two color sizes": {{1, 2, 2}, {2, 2, 1}, {3, 1, 1}}, "small first plane": {{1, 1, 1}, {2, 2, 2}, {3, 2, 2}},
	"CMYK": {{1, 1, 1}, {2, 1, 1}, {3, 1, 1}, {4, 1, 1}}, "CMYK 4:2:0": {{1, 2, 2}, {2, 1, 1}, {3, 1, 1}, {4, 2, 2}},
}

// TestEstimate: the estimate is never below what a decode allocates in all,
// which is more than it ever holds at once. For a normal photo it is not far
// above it either (E02-REQ-37).
func TestEstimate(t *testing.T) {
	const w, h = 1601, 1203
	// What these images take besides what grows with them: 0.97 MB at most, as
	// measured, most of it the thumbnail. It must stay well below w*h.
	const allowance = 1_100_000
	files := map[string][]byte{
		"GIF": gifOf(t, w, h, false), "interlaced GIF": gifOf(t, w, h, true),
		"wide PNG": rawPNG(2_000_000, 1, 8, 6, 0, nil), "tall PNG": rawPNG(1, 200_000, 16, 6, 1, nil),
		"wide interlaced PNG": rawPNG(1_000_000, 3, 16, 6, 1, nil),
	}
	for name, parts := range layouts {
		for _, progressive := range []bool{false, true} {
			kind := map[bool]string{false: " JPEG", true: " progressive JPEG"}[progressive]
			c := crafted{w: w, h: h, parts: parts, progressive: progressive, scans: 9, extra: jfif}
			if len(parts) == 4 {
				c.extra = adobe
			}
			if !progressive {
				c.scans = 0
			}
			files[name+kind] = c.bytes()
			if name == "RGB" { // a later marker takes the JFIF one back
				c.late = segment(0xe0, []byte("other")...)
				files[name+", late,"+kind] = c.bytes()
			}
			if name == "4:2:0" {
				c.extra = adobe
				files[name+", Adobe,"+kind] = c.bytes()
			}
		}
	}
	for _, interlace := range []byte{0, 1} {
		for _, c := range []struct {
			depth, colors byte
			transparent   []byte
		}{
			{1, 0, nil}, {1, 0, []byte{0, 0}}, {8, 0, nil}, {8, 0, []byte{0, 0}}, {16, 0, nil}, {16, 0, []byte{0, 0}},
			{8, 2, nil}, {8, 2, make([]byte, 6)}, {16, 2, nil}, {16, 2, make([]byte, 6)}, {1, 3, nil}, {8, 3, nil}, {8, 3, []byte{0}},
			{8, 4, nil}, {16, 4, nil}, {8, 6, nil}, {16, 6, nil},
		} {
			files[fmt.Sprintf("PNG %d %d %d %d", c.depth, c.colors, interlace, len(c.transparent))] = rawPNG(w, h, c.depth, c.colors, interlace, c.transparent)
		}
	}
	tight := map[string]bool{"4:2:0 JPEG": true, "4:2:0 progressive JPEG": true, "gray JPEG": true, "PNG 8 6 0 0": true, "PNG 16 6 0 0": true, "GIF": false}
	for name, file := range files {
		m := maker{time.Now, decodeImage}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, estimate, err := m.make(t.Context(), bytes.NewReader(file), int64(len(file)))
		runtime.ReadMemStats(&after)
		took := int64(after.TotalAlloc - before.TotalAlloc) // #nosec G115 -- far below the limit
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		// Nearly all of the overhead is left out, or it would hide a byte a pixel.
		if grows := estimate - overhead + allowance; took > grows {
			t.Errorf("%s: %d bytes allocated, but the estimate is %d without the overhead", name, took, grows)
		}
		if tight[name] && estimate-overhead > took*11/10 {
			t.Errorf("%s: %d bytes allocated, far under the estimate of %d", name, took, estimate)
		}
	}
}

// TestInARow: the images of large decodes do not add up (threat D5).
func TestInARow(t *testing.T) {
	file := rawPNG(5000, 4000, 8, 6, 0, nil) // 80 MB each
	var peak uint64
	m := maker{time.Now, func(format string, r io.Reader) (image.Image, error) {
		img, err := decodeImage(format, r)
		var s runtime.MemStats
		runtime.ReadMemStats(&s)
		peak = max(peak, s.HeapInuse)
		return img, err
	}}
	for range 4 {
		if _, err := m.thumbnail(t.Context(), bytes.NewReader(file), int64(len(file))); err != nil {
			t.Fatal(err)
		}
	}
	if peak < 80_000_000 || peak > 120_000_000 {
		t.Errorf("up to %d bytes in use, want about those of one image", peak)
	}
	var s runtime.MemStats
	runtime.ReadMemStats(&s)
	if held := s.HeapSys - s.HeapReleased; held > 40_000_000 {
		t.Errorf("%d bytes not given back at the end", held)
	}
}

// endless is a JPEG whose data never ends.
func endless() io.Reader {
	photo := crafted{w: 64, h: 64, parts: gray}.bytes()
	return io.MultiReader(bytes.NewReader(photo[:len(photo)-2]), zeros{})
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

type counting struct {
	io.Reader
	n int
}

func (c *counting) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.n += n
	return n, err
}

// TestTimeLimit: a decode stops at its first read after 10 s, and the time
// before it starts does not count (E02-REQ-38, threat D5).
func TestTimeLimit(t *testing.T) {
	begin := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	clock := begin
	m := maker{func() time.Time { clock = clock.Add(100 * time.Millisecond); return clock }, decodeImage}
	file := &counting{Reader: endless()}
	_, err := m.thumbnail(t.Context(), file, maxFile)
	if !errors.Is(err, errTime) {
		t.Errorf("%v, want the time limit", err)
	}
	wantFailure(t, "too slow", err)
	if d := clock.Sub(begin); d < maxTime || d > maxTime+time.Second || file.n > 200_000 {
		t.Errorf("stopped after %s and %d bytes", d, file.n)
	}

	// A disk that takes half a minute to start.
	clock = begin
	m.now = func() time.Time { return clock }
	photo := crafted{w: 64, h: 64, parts: gray}.bytes()
	slow := io.MultiReader(readerFunc(func([]byte) (int, error) { clock = clock.Add(30 * time.Second); return 0, io.EOF }), bytes.NewReader(photo))
	if _, err := m.thumbnail(t.Context(), slow, int64(len(photo))); err != nil {
		t.Errorf("a slow first read: %v", err)
	}

	// The time also counts once the decoder is done.
	clock = begin
	m.decode = func(string, io.Reader) (image.Image, error) {
		clock = clock.Add(maxTime)
		return image.NewGray(image.Rect(0, 0, 8, 8)), nil
	}
	if _, err := m.thumbnail(t.Context(), bytes.NewReader(photo), int64(len(photo))); !errors.Is(err, errTime) {
		t.Errorf("%v, want the time limit", err)
	}
}

// TestSlowDisk: the time that the disk takes is not the file's fault. A decode
// still stops after 10 s, and the header after 60 s (E02-REQ-38, E02-REQ-41).
func TestSlowDisk(t *testing.T) {
	begin := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	// run decodes an endless JPEG, from a disk that takes a while for each read,
	// with a decoder that does so too.
	run := func(disk, decoder time.Duration, file io.Reader) (time.Duration, error) {
		clock := begin
		m := maker{func() time.Time { return clock }, func(format string, r io.Reader) (image.Image, error) {
			return decodeImage(format, readerFunc(func(b []byte) (int, error) { clock = clock.Add(decoder); return r.Read(b) }))
		}}
		_, err := m.thumbnail(t.Context(), readerFunc(func(b []byte) (int, error) { clock = clock.Add(disk); return file.Read(b) }), maxFile)
		return clock.Sub(begin), err
	}
	// The source reads 128 times for each of the disk's reads, of 64 kB.
	for name, c := range map[string]struct {
		disk, decoder time.Duration
		want          error
	}{
		"the disk":              {time.Second, 0, errSlowDisk},
		"one long read":         {15 * time.Second, 0, errSlowDisk},
		"mostly the disk":       {time.Second, 5 * time.Millisecond, errSlowDisk},
		"mostly the decoder":    {time.Second, 10 * time.Millisecond, errTime},
		"nothing but the image": {0, 10 * time.Millisecond, errTime},
	} {
		took, err := run(c.disk, c.decoder, endless())
		if err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if took < maxTime || took > maxTime+2*c.disk+time.Second {
			t.Errorf("%s: stopped after %s", name, took)
		}
	}
	if _, ok := errors.AsType[*Failure](errSlowDisk); ok {
		t.Error("a slow disk counts as a failure of the file")
	}

	// A header that goes on for longer than one read of the disk.
	header := func() io.Reader {
		return io.MultiReader(bytes.NewReader([]byte{0xff, 0xd8}), zeros{})
	}
	took, err := run(7*time.Second, 0, header())
	if _, ok := errors.AsType[*Failure](err); ok || err != errHeaderTime {
		t.Errorf("a slow header: %v, want %v", err, errHeaderTime)
	}
	if took < maxHeaderTime || took > maxHeaderTime+7*time.Second {
		t.Errorf("a slow header: stopped after %s", took)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

// TestNotTheFile: a client that leaves and a disk that fails say nothing about
// the file (E02-REQ-38, E02-REQ-41).
func TestNotTheFile(t *testing.T) {
	photo := crafted{w: 640, h: 640, parts: yuv420}.bytes()
	broken := errors.New("read: input/output error")
	for _, at := range []int{0, 1, 30, len(photo) - 50} {
		ctx, leave := context.WithCancel(t.Context())
		file := io.MultiReader(bytes.NewReader(photo[:at]), readerFunc(func([]byte) (int, error) { leave(); return 0, nil }), endless())
		if _, err := Thumbnail(ctx, file, maxFile); !errors.Is(err, context.Canceled) {
			t.Errorf("the client left after %d bytes: %v", at, err)
		}
		if _, err := Thumbnail(t.Context(), io.MultiReader(bytes.NewReader(photo[:at]), iotest.ErrReader(broken)), maxFile); err != broken {
			t.Errorf("the disk failed after %d bytes: %v", at, err)
		}
	}
}

// TestPanic: a decoder that panics fails the thumbnail and nothing else
// (E02-REQ-40).
func TestPanic(t *testing.T) {
	photo := crafted{w: 8, h: 8, parts: gray}.bytes()
	m := maker{time.Now, func(string, io.Reader) (image.Image, error) { panic("s3cr3t") }}
	_, err := m.thumbnail(t.Context(), bytes.NewReader(photo), int64(len(photo)))
	if f, ok := errors.AsType[*Failure](err); !ok || !f.Panic || f.Why != "the decoder panicked with a string" {
		t.Errorf("%v, want a panic, without its value", err)
	}
	thumbOf(t, photo)

	// The memory of a large one is still known, so that it is given back.
	large := crafted{w: 4000, h: 4000, parts: gray}.bytes()
	_, taken, err := m.make(t.Context(), bytes.NewReader(large), int64(len(large)))
	if f, ok := errors.AsType[*Failure](err); !ok || !f.Panic || taken < 16_000_000 {
		t.Errorf("a panic in a large decode: %d bytes taken, %v", taken, err)
	}
}

// TestSamePixels: the decoder gets a header that Shelf put together, and makes
// the same image of it as of the file itself.
func TestSamePixels(t *testing.T) {
	marker := func(transform byte) []byte { return append(bytes.Clone(adobe[:len(adobe)-1]), transform) }
	extras := map[string][]byte{
		"none": nil, "JFIF": jfif, "Adobe 0": marker(0), "Adobe 1": marker(1), "Adobe 2": marker(2),
		"JFIF and Adobe 0": append(bytes.Clone(jfif), marker(0)...), "Adobe 2 and JFIF": append(marker(2), jfif...),
	}
	parts := maps.Clone(layouts)
	parts["YCbCr with the letters RGB in another order"] = []part{{'B', 1, 1}, {'G', 1, 1}, {'R', 1, 1}}
	decoded, all := 0, 2*len(parts)*len(extras)
	for name, parts := range parts {
		for extra, segments := range extras {
			for _, progressive := range []bool{false, true} {
				what := fmt.Sprintf("%s, %s, progressive %v", name, extra, progressive)
				c := crafted{w: 100, h: 70, parts: parts, progressive: progressive, colors: []int{300, -400, 450, -280}[:len(parts)]}
				// Shelf drops the first and the last of these.
				c.extra = bytes.Join([][]byte{exif(binary.LittleEndian, 1), segments, segment(0xfe, []byte("comment")...)}, nil)
				file := c.bytes()
				want, wantErr := jpeg.Decode(bytes.NewReader(file))
				var got image.Image
				m := maker{time.Now, func(format string, r io.Reader) (image.Image, error) {
					var err error
					got, err = decodeImage(format, r)
					return got, err
				}}
				_, err := m.thumbnail(t.Context(), bytes.NewReader(file), int64(len(file)))
				if (err != nil) != (wantErr != nil) {
					t.Errorf("%s: %v, and the file itself gives %v", what, err, wantErr)
				}
				if wantErr != nil { // four parts need an Adobe marker, and RGB allows no other layouts
					continue
				}
				decoded++
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s: not the image of the file itself", what)
				}
				if r, g, b, _ := want.At(50, 35).RGBA(); len(parts) > 1 && r == g && g == b {
					t.Errorf("%s: it is gray, so this checks little", what)
				}
			}
		}
	}
	if decoded < all*3/4 {
		t.Errorf("only %d of %d files are images", decoded, all)
	}
}

func addSeeds(f *testing.F) {
	for _, b := range [][]byte{
		crafted{w: 40, h: 30, parts: yuv420, extra: append(exif(binary.LittleEndian, 6), jfif...)}.bytes(),
		crafted{w: 40, h: 30, parts: rgbJPEG, extra: exif(binary.BigEndian, 3), progressive: true, scans: 3}.bytes(),
		crafted{w: 40, h: 30, parts: yuv444, late: adobe}.bytes(),
		crafted{w: 40, h: 30, parts: append(yuv444[:3:3], part{4, 1, 1}), extra: adobe}.bytes(),
		rawPNG(40, 30, 8, 6, 0, nil), rawPNG(40, 30, 16, 2, 1, make([]byte, 6)), rawPNG(40, 30, 4, 3, 0, nil),
		gifOf(f, 40, 30, false), gifOf(f, 40, 30, true),
	} {
		f.Add(b)
	}
}

// FuzzHeader: any bytes give a header that makes sense, or an error.
func FuzzHeader(f *testing.F) {
	addSeeds(f)
	f.Add(exif(binary.LittleEndian, 6)[4:])
	f.Fuzz(func(t *testing.T, b []byte) {
		if o := orientation(b); o < 0 || o > 8 {
			t.Errorf("orientation %d", o)
		}
		h, err := readHeader(bufio.NewReader(bytes.NewReader(b)))
		if err != nil {
			return
		}
		if h.turn < 1 || h.turn > 8 || h.width < 0 || h.height < 0 || h.estimate() < overhead {
			t.Errorf("%+v, estimate %d", h, h.estimate())
		}
	})
}

// FuzzEstimate: whatever the bytes, a decode that the estimate allows allocates
// no more than that.
func FuzzEstimate(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, b []byte) {
		h, err := readHeader(bufio.NewReader(bytes.NewReader(b)))
		// The decoders allocate a little for each part of a long file, and free it
		// again, which this would count.
		if err != nil || len(b) > 4096 || h.estimate() > 50_000_000 {
			return
		}
		m := maker{time.Now, decodeImage}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, estimate, err := m.make(t.Context(), bytes.NewReader(b), int64(len(b)))
		runtime.ReadMemStats(&after)
		took := int64(after.TotalAlloc - before.TotalAlloc) // #nosec G115 -- far below the limit
		if took > estimate {
			t.Errorf("%d bytes allocated, but the estimate is %d (%v)", took, estimate, err)
		}
		if f, ok := errors.AsType[*Failure](err); ok && f.Panic {
			t.Error(f)
		}
	})
}
