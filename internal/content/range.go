package content

import (
	"math"
	"strconv"
	"strings"
)

// span is a part of a file: length bytes from start on.
type span struct{ start, length int64 }

// parseRange reads the Range headers of a GET for a file of this size. partial
// is false if they ask for nothing that Shelf supports; the answer is then the
// whole file, as RFC 9110 allows. If partial is true and the span is empty, the
// range lies outside the file.
//
// Shelf supports one range of bytes: "first-last", "first-" or "-suffix". The
// end may lie past the file's.
func parseRange(headers []string, size int64) (s span, partial bool) {
	if len(headers) != 1 {
		return span{}, false
	}
	unit, spec, _ := strings.Cut(headers[0], "=")
	from, to, dash := strings.Cut(spec, "-")
	if !strings.EqualFold(unit, "bytes") || !dash {
		return span{}, false
	}
	if from == "" { // the last bytes
		n, ok := number(to)
		if !ok {
			return span{}, false
		}
		n = min(n, size)
		return span{size - n, n}, true
	}
	first, ok := number(from)
	if !ok {
		return span{}, false
	}
	last := int64(math.MaxInt64)
	if to != "" {
		if last, ok = number(to); !ok || last < first {
			return span{}, false
		}
	}
	if first >= size {
		return span{}, true
	}
	return span{first, min(last, size-1) - first + 1}, true
}

// number reads decimal digits and nothing else. One that is too large for int64
// is past the end of any file, and so is the largest int64.
func number(s string) (int64, bool) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return math.MaxInt64, true // only its size can be wrong
	}
	return n, true
}
