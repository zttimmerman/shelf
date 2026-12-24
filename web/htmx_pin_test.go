package web

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// htmxSHA256 is the SHA-256 of htmx 2.0.11 dist/htmx.min.js, from the htmx pin ADR.
const htmxSHA256 = "d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717"

func TestVendoredHTMXMatchesPin(t *testing.T) {
	b, err := staticFS.ReadFile("static/htmx.min.js")
	if err != nil {
		t.Fatalf("read vendored htmx: %v", err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != htmxSHA256 {
		t.Fatalf("web/static/htmx.min.js does not match the htmx pin ADR:\n expected SHA-256 %s\n   actual SHA-256 %s", htmxSHA256, got)
	}
}
