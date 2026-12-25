package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/reqlog"
)

// What the file holds, and every failure of the file side, is tested in
// internal/state, where lint allows file calls. Here the file side either
// works or, with no state directory, fails.

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func open(t *testing.T, dir string, stdout io.Writer) *Writer {
	t.Helper()
	w := Open(dir, reqlog.New(stdout))
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func missing(t *testing.T) string { return filepath.Join(t.TempDir(), "none") }

func lines(t *testing.T, log string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for l := range strings.Lines(log) {
		m := map[string]any{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not a JSON line: %.200q", l)
		}
		out = append(out, m)
	}
	return out
}

func TestStdoutFields(t *testing.T) {
	var out bytes.Buffer
	w := open(t, t.TempDir(), &out)
	if err := w.Write(Entry{"id1", "alice@example.com", "100.64.0.1", "delete", "media", "a/<b>\n\"c\"", "ok"}); err != nil {
		t.Fatal(err)
	}
	got := lines(t, out.String())
	if len(got) != 1 {
		t.Fatalf("want one line: %s", &out)
	}
	l := got[0]
	for _, k := range []string{"ts", "time"} {
		s, _ := l[k].(string)
		if _, err := time.Parse(time.RFC3339, s); err != nil || !strings.HasSuffix(s, "Z") {
			t.Errorf("%s is not an RFC 3339 UTC time: %q", k, s)
		}
		delete(l, k)
	}
	want := map[string]any{
		"level": "INFO", "msg": "audit", "request_id": "id1", "sub": "alice@example.com", "source_ip": "100.64.0.1",
		"action": "delete", "root": "media", "path": "a/<b>\n\"c\"", "result": "ok",
	}
	if !maps.Equal(l, want) {
		t.Errorf("got %v, want %v", l, want)
	}
}

func TestGuard(t *testing.T) {
	var out bytes.Buffer
	for _, c := range []struct {
		name    string
		dir     string
		stdout  io.Writer
		proceed bool
	}{
		{"both work", t.TempDir(), &out, true},
		{"file fails", missing(t), &out, true},
		{"stdout fails", t.TempDir(), brokenPipe{}, true},
		{"both fail", missing(t), brokenPipe{}, false},
	} {
		if err := open(t, c.dir, c.stdout).Write(Entry{RequestID: "id1"}); (err == nil) != c.proceed {
			t.Errorf("%s: Write returned %v, may proceed should be %t", c.name, err, c.proceed)
		}
	}
}

func TestFileFailureIsLogged(t *testing.T) {
	var out bytes.Buffer
	w := open(t, missing(t), &out)
	out.Reset() // the line about the failed start
	if err := w.Write(Entry{RequestID: "id1"}); err != nil {
		t.Fatal(err)
	}
	l := lines(t, out.String())
	if len(l) != 2 || l[0]["msg"] != "audit" || l[1]["level"] != "ERROR" || l[1]["request_id"] != "id1" || l[1]["step"] != "dir" {
		t.Errorf("want the stdout copy and one ERROR line with request ID and step: %s", &out)
	}
}

// chunks passes each write on in pieces, as a pipe does with a line over
// PIPE_BUF. Only a lock above it keeps lines whole.
type chunks struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (c *chunks) Write(p []byte) (int, error) {
	for q := p; len(q) > 0; {
		n := min(4096, len(q))
		c.mu.Lock()
		c.b.Write(q[:n])
		c.mu.Unlock()
		q = q[n:]
	}
	return len(p), nil
}

// TestLargeLinesStayWhole writes large audit lines and ordinary log lines at
// once. Every stdout line must parse.
func TestLargeLinesStayWhole(t *testing.T) {
	const workers, each = 8, 10
	var out chunks
	log := reqlog.New(&out)
	w := Open(t.TempDir(), log)
	t.Cleanup(func() { _ = w.Close() })
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			for j := range each {
				if err := w.Write(Entry{RequestID: fmt.Sprint(i, "-", j), Path: strings.Repeat("x", 60000)}); err != nil {
					t.Error(err)
				}
			}
		})
		wg.Go(func() {
			for range each * 20 {
				log.With("listener", "app").Info("request")
			}
		})
	}
	wg.Wait()
	count := map[any]int{}
	for _, l := range lines(t, out.b.String()) {
		count[l["msg"]]++
	}
	if count["audit"] != workers*each || count["request"] != workers*each*20 || len(count) != 2 {
		t.Errorf("line counts: %v", count)
	}
}
