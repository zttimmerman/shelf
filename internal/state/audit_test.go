package state_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/state"
)

const (
	mib     = 1 << 20
	entrySz = 64 << 10
)

var errInjected = errors.New("injected")

// syncBuffer is a stdout that several goroutines may use.
type syncBuffer struct {
	mu   sync.Mutex
	b    bytes.Buffer
	fail bool
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return 0, errInjected
	}
	return s.b.Write(p)
}

// rig is the real audit.Writer on real files, with a hook at each step.
type rig struct {
	t      *testing.T
	dir    string // the audit folder
	w      *audit.Writer
	file   *state.Audit
	stdout *syncBuffer
	broken string // the step that fails
	seen   int    // stdout lines that take has returned
}

// newRig returns a rig on a new state directory, not opened yet.
func newRig(t *testing.T) *rig {
	t.Helper()
	return &rig{t: t, dir: filepath.Join(t.TempDir(), "audit"), stdout: &syncBuffer{}}
}

func (r *rig) open(o state.Options) *rig {
	r.t.Helper()
	log := reqlog.New(r.stdout)
	if o.Fault == nil {
		o.Fault = func(step string) error {
			if step == r.broken {
				return errInjected
			}
			return nil
		}
	}
	r.file = state.OpenAuditWith(filepath.Dir(r.dir), log, o)
	r.w = audit.New(r.file, log)
	r.t.Cleanup(func() { _ = r.w.Close() })
	return r
}

// put creates a file in the audit folder, as an earlier run would have.
func (r *rig) put(name, content string) {
	r.t.Helper()
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) read(name string) string {
	r.t.Helper()
	return readIn(r.t, r.dir, name)
}

func readIn(t *testing.T, dir, name string) string {
	t.Helper()
	d, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	b, err := d.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// write writes an entry that must be allowed to proceed.
func (r *rig) write(id string) {
	r.t.Helper()
	if err := r.w.Write(entry(id)); err != nil {
		r.t.Errorf("%s: the action may not proceed: %v", id, err)
	}
}

func entry(id string) audit.Entry {
	return audit.Entry{RequestID: id, Subject: "alice@example.com", SourceIP: "100.64.0.1", Action: "sign-in", Result: "ok"}
}

// names lists the audit folder without the lock file.
func (r *rig) names() []string {
	r.t.Helper()
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Name() != "lock" {
			out = append(out, e.Name())
		}
	}
	return out
}

// ids counts each request ID over all audit files, and the lines that do not
// parse.
func (r *rig) ids() (ids map[string]int, bad int) {
	r.t.Helper()
	ids = map[string]int{}
	for _, name := range r.names() {
		for l := range strings.Lines(r.read(name)) {
			var e struct {
				ID string `json:"request_id"`
			}
			if json.Unmarshal([]byte(l), &e) != nil || !strings.HasSuffix(l, "\n") {
				bad++
				continue
			}
			ids[e.ID]++
		}
	}
	return ids, bad
}

type line map[string]any

// take returns the stdout lines written since the last call.
func (r *rig) take() []line {
	r.t.Helper()
	r.stdout.mu.Lock()
	defer r.stdout.mu.Unlock()
	var out []line
	for l := range strings.Lines(r.stdout.b.String()) {
		m := line{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			r.t.Fatalf("stdout line is not JSON: %.200q", l)
		}
		out = append(out, m)
	}
	fresh := out[r.seen:]
	r.seen = len(out)
	return fresh
}

// summary is a line as "level msg request_id step".
func summary(ls []line) []string {
	var out []string
	for _, l := range ls {
		s := fmt.Sprint(l["level"], " ", l["msg"])
		for _, k := range []string{"request_id", "step", "file"} {
			if v, ok := l[k]; ok {
				s += fmt.Sprint(" ", v)
			}
		}
		out = append(out, s)
	}
	return out
}

func (r *rig) wantLog(want ...string) {
	r.t.Helper()
	if got := summary(r.take()); !slices.Equal(got, want) {
		r.t.Errorf("stdout lines:\n got %q\nwant %q", got, want)
	}
}

func (r *rig) wantCount(id string, want int) {
	r.t.Helper()
	ids, _ := r.ids()
	if ids[id] != want {
		r.t.Errorf("entry %s is in the files %d times, want %d", id, ids[id], want)
	}
}

func failed(id, step string) string { return "ERROR audit file write failed " + id + " " + step }

func off(step string) string {
	return "ERROR audit file off, entries go to stdout only " + step
}

const onAgain = "INFO audit file on again"

// size is the length of the file line of an entry.
func size(t *testing.T, e audit.Entry) int {
	t.Helper()
	r := newRig(t).open(state.Options{})
	if err := r.w.Write(e); err != nil {
		t.Fatal(err)
	}
	return len(r.read("audit.jsonl"))
}

// sized returns an entry whose file line has exactly n bytes.
func sized(t *testing.T, id string, n int) audit.Entry {
	t.Helper()
	e := entry(id)
	e.Path = strings.Repeat("p", n-size(t, e))
	return e
}

// full is one line of n bytes that is not JSON.
func full(n int) string { return strings.Repeat("x", n-1) + "\n" }

// --- layout and format -------------------------------------------------------

func TestFreshStart(t *testing.T) {
	r := newRig(t).open(state.Options{})
	for name, want := range map[string]fs.FileMode{
		".": fs.ModeDir | 0o700, "audit.jsonl": 0o600, "lock": 0o600,
	} {
		fi, err := os.Stat(filepath.Join(r.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode() != want {
			t.Errorf("%s: mode %v, want %v", name, fi.Mode(), want)
		}
	}
	if got := r.names(); !slices.Equal(got, []string{"audit.jsonl"}) {
		t.Errorf("files: %q", got)
	}
	r.wantLog()
}

func TestStateDirAppearsLater(t *testing.T) {
	base := filepath.Join(t.TempDir(), "state")
	r := newRig(t)
	r.dir = filepath.Join(base, "audit")
	r.open(state.Options{})
	r.wantLog(off("dir"))
	if _, err := os.Stat(base); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the state directory was created: %v", err)
	}
	r.write("a")
	r.wantLog("INFO audit a", failed("a", "dir"))
	if err := os.Mkdir(base, 0o700); err != nil {
		t.Fatal(err)
	}
	r.write("b")
	r.wantLog(onAgain, "INFO audit b")
	r.wantCount("a", 0)
	r.wantCount("b", 1)
}

func TestTwoEqualCopies(t *testing.T) {
	r := newRig(t).open(state.Options{})
	e := entry("a")
	if err := r.w.Write(e); err != nil {
		t.Fatal(err)
	}
	e.RequestID, e.Root, e.Path = "b", "media", "a/<b>&\n\"é\u2028"
	if err := r.w.Write(e); err != nil {
		t.Fatal(err)
	}
	out := r.take()
	var file []line
	for l := range strings.Lines(r.read("audit.jsonl")) {
		m := line{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatal(err)
		}
		file = append(file, m)
	}
	if len(out) != 2 || len(file) != 2 {
		t.Fatalf("%d stdout and %d file lines, want 2 and 2", len(out), len(file))
	}
	fields := []string{"action", "path", "request_id", "result", "root", "source_ip", "sub", "ts"}
	for i, m := range file {
		if got := slices.Sorted(maps.Keys(m)); !slices.Equal(got, fields) {
			t.Errorf("file fields: %q", got)
		}
		if out[i]["msg"] != "audit" {
			t.Errorf("stdout msg: %v", out[i]["msg"])
		}
		for _, k := range []string{"time", "level", "msg"} {
			delete(out[i], k)
		}
		if !maps.Equal(m, out[i]) {
			t.Errorf("the copies differ:\nfile   %v\nstdout %v", m, out[i])
		}
	}
	if file[0]["root"] != "" || file[0]["path"] != "" || file[1]["path"] != e.Path {
		t.Errorf("root and path: %v", file)
	}
}

// --- append-only (R2) --------------------------------------------------------

func wantAppendOnly(t *testing.T, r *rig) {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", r.file.LiveFD()))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "flags:")
	word := strings.Fields(rest)
	if !ok || len(word) == 0 {
		t.Fatalf("no flags in %q", b)
	}
	flags, err := strconv.ParseInt(word[0], 8, 64)
	if err != nil {
		t.Fatal(err)
	}
	if flags&int64(os.O_WRONLY) == 0 || flags&int64(os.O_APPEND) == 0 || flags&int64(os.O_RDWR) != 0 {
		t.Errorf("live file flags %#o: want O_WRONLY and O_APPEND, not O_RDWR", flags)
	}
}

func TestAppendOnlyFlags(t *testing.T) {
	r := newRig(t).open(state.Options{FileBytes: int64(size(t, entry("a")))})
	wantAppendOnly(t, r)
	r.write("a")
	r.write("b")
	if got := r.names(); !slices.Equal(got, []string{"audit-000001.jsonl", "audit.jsonl"}) {
		t.Fatalf("no rotation: %q", got)
	}
	wantAppendOnly(t, r)
}

// --- rotation ----------------------------------------------------------------

func TestRotatesAtTheLimit(t *testing.T) {
	r := newRig(t)
	last := sized(t, "last", 1000)
	before := full(10*mib - 1000)
	r.put("audit.jsonl", before)
	r.open(state.Options{}) // the production limits
	if err := r.w.Write(last); err != nil {
		t.Fatal(err)
	}
	if got := len(r.read("audit.jsonl")); got != 10*mib || len(r.names()) != 1 {
		t.Fatalf("live file of %d bytes, files %q: want exactly the limit and no rotation", got, r.names())
	}
	snapshot := r.read("audit.jsonl")
	r.write("next")
	if r.read("audit-000001.jsonl") != snapshot {
		t.Error("the rotated file is not the old live file")
	}
	if live := r.read("audit.jsonl"); strings.Count(live, "\n") != 1 || !strings.Contains(live, `"next"`) {
		t.Errorf("new live file: %q", live)
	}
}

// TestConcurrentWriters keeps every rotated file, to find each entry once.
func TestConcurrentWriters(t *testing.T) {
	const workers, each = 8, 60
	r := newRig(t).open(state.Options{FileBytes: 2000, Keep: 10000})
	r.write("first")
	snapshot := r.read("audit.jsonl")
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			for j := range each {
				if err := r.w.Write(entry(fmt.Sprint(i, "-", j))); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	ids, bad := r.ids()
	if bad != 0 || len(ids) != workers*each+1 {
		t.Errorf("%d request IDs, %d bad lines, want %d and 0", len(ids), bad, workers*each+1)
	}
	for id, n := range ids {
		if n != 1 {
			t.Errorf("%s is in the files %d times", id, n)
		}
	}
	if n := len(r.names()); n < 20 {
		t.Errorf("only %d files, want many rotations", n)
	}
	if !strings.HasPrefix(r.read("audit-000001.jsonl"), snapshot) {
		t.Error("bytes written before the rotation have changed")
	}
	copies := 0
	for _, l := range r.take() {
		if l["msg"] == "audit" {
			copies++
		}
		if l["level"] == "ERROR" {
			t.Errorf("error line: %v", l)
		}
	}
	if copies != workers*each+1 {
		t.Errorf("%d stdout copies", copies)
	}
}

func TestRetentionAndBound(t *testing.T) {
	const limit, writes = 1000, 80
	r := newRig(t).open(state.Options{FileBytes: limit})
	var deleted []string
	for i := range writes {
		r.write(fmt.Sprintf("e%03d", i))
		total := 0
		for _, n := range r.names() {
			total += len(r.read(n))
		}
		if total > 10*limit {
			t.Fatalf("after entry %d: %d bytes, over the bound of %d", i, total, 10*limit)
		}
	}
	for _, l := range r.take() {
		if l["msg"] == "audit file deleted" {
			deleted = append(deleted, fmt.Sprint(l["file"]))
		}
	}
	got := r.names()
	if len(got) != 10 || len(deleted) == 0 {
		t.Fatalf("files %q, deleted %q", got, deleted)
	}
	var want []string // every number once: the deleted ones, then the kept ones
	for n := 1; n <= len(deleted)+9; n++ {
		want = append(want, fmt.Sprintf("audit-%06d.jsonl", n))
	}
	if all := slices.Concat(deleted, got[:9]); !slices.Equal(all, want) {
		t.Errorf("deleted, then kept: %q", all)
	}
}

func TestNumbersPastSixDigits(t *testing.T) {
	r := newRig(t)
	r.put("audit-999998.jsonl", "a\n")
	r.put("audit-999999.jsonl", "b\n")
	r.put("audit.jsonl", full(1000))
	r.open(state.Options{FileBytes: 1000, Keep: 2})
	r.wantLog("INFO audit file deleted audit-999998.jsonl")
	if got := r.names(); !slices.Equal(got, []string{"audit-1000000.jsonl", "audit-999999.jsonl", "audit.jsonl"}) {
		t.Errorf("files: %q", got)
	}
}

func TestOddNamesAreKept(t *testing.T) {
	odd := []string{
		"audit-0000001.jsonl", "audit-12345.jsonl", "audit-00001x.jsonl", "audit-000000.jsonl", "audit--00001.jsonl",
		"audit-+00001.jsonl", "audit-000001.jsonl.bak", "Audit-000001.jsonl", "audit-99999999999999999999.jsonl", "000001",
	}
	r := newRig(t)
	for _, n := range odd {
		r.put(n, "x\n")
	}
	for n := 2; n <= 5; n++ {
		r.put(fmt.Sprintf("audit-%06d.jsonl", n), "x\n")
	}
	// Empty, so a careless Remove would delete it.
	if err := os.Mkdir(filepath.Join(r.dir, "audit-000001.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.open(state.Options{Keep: 1})
	r.wantLog("INFO audit file deleted audit-000002.jsonl", "INFO audit file deleted audit-000003.jsonl", "INFO audit file deleted audit-000004.jsonl")
	want := append(odd, "audit-000001.jsonl", "audit-000005.jsonl", "audit.jsonl")
	slices.Sort(want)
	if got := r.names(); !slices.Equal(got, want) {
		t.Errorf("files:\n got %q\nwant %q", got, want)
	}
}

// TestLastNumber: with no number left, the live file stays as it is.
func TestLastNumber(t *testing.T) {
	r := newRig(t)
	r.put("audit-9223372036854775807.jsonl", "x\n")
	r.put("audit.jsonl", full(1000))
	r.open(state.Options{FileBytes: 1000})
	r.wantLog(off("rename"))
	if r.read("audit.jsonl") != full(1000) || len(r.names()) != 2 {
		t.Errorf("files: %q", r.names())
	}
}

func TestEntryLimit(t *testing.T) {
	fits, over := sized(t, "fits", entrySz), sized(t, "over", entrySz+1)
	r := newRig(t).open(state.Options{})
	for _, e := range []audit.Entry{fits, over} {
		if err := r.w.Write(e); err != nil {
			t.Errorf("%s: the action may not proceed: %v", e.RequestID, err)
		}
	}
	r.wantLog("INFO audit fits", "INFO audit over", failed("over", "size"))
	r.wantCount("fits", 1)
	r.wantCount("over", 0)
	r.write("next")
	if live := r.read("audit.jsonl"); strings.Count(live, "\n") != 2 {
		t.Error("the refused entry changed the file")
	}
	r.wantCount("next", 1)
}

// --- torn lines --------------------------------------------------------------

func TestTornLineAtStart(t *testing.T) {
	r := newRig(t)
	r.put("audit.jsonl", "{\"request_id\":\"old\"}\n{\"torn")
	r.open(state.Options{})
	r.write("a")
	r.write("b")
	ids, bad := r.ids()
	if bad != 1 || ids["old"] != 1 || ids["a"] != 1 || ids["b"] != 1 {
		t.Errorf("IDs %v, %d bad lines, want 1 bad", ids, bad)
	}
	if strings.Contains(r.read("audit.jsonl"), "\n\n") {
		t.Error("a blank line")
	}
}

// TestPendingNewlineCounts: the torn file, the entry and the \n between them
// are one byte over the limit; without the \n they would fit.
func TestPendingNewlineCounts(t *testing.T) {
	n := size(t, entry("a"))
	r := newRig(t)
	r.put("audit.jsonl", strings.Repeat("x", 1000-n))
	r.open(state.Options{FileBytes: 1000})
	r.write("a")
	if got := len(r.read("audit-000001.jsonl")); got != 1000-n {
		t.Errorf("rotated file of %d bytes, want %d", got, 1000-n)
	}
	if live := r.read("audit.jsonl"); !strings.HasPrefix(live, "{") || len(live) != n {
		t.Errorf("new live file: %q", live)
	}
}

// TestPartialWrite tears the second line after 40 bytes. The third has just
// room behind it and a \n, or is one byte over, so the size must count the
// torn part.
func TestPartialWrite(t *testing.T) {
	const torn = 40
	n := size(t, entry("a"))
	for _, short := range []int{0, 1} {
		t.Run(fmt.Sprintf("%d bytes short", short), func(t *testing.T) {
			tear := false
			r := newRig(t).open(state.Options{
				FileBytes: int64(n + torn + 1 + n - short),
				Write: func(f *os.File, b []byte) (int, error) {
					if !tear {
						return f.Write(b)
					}
					k, err := f.Write(b[:torn])
					return k, errors.Join(err, syscall.ENOSPC)
				},
			})
			r.write("a")
			tear = true
			r.write("b")
			tear = false
			before := r.read("audit.jsonl")
			r.write("c")
			r.wantLog("INFO audit a", "INFO audit b", failed("b", "write"), "INFO audit c")
			if ids, bad := r.ids(); bad != 1 || ids["a"] != 1 || ids["b"] != 0 || ids["c"] != 1 {
				t.Errorf("IDs %v, %d bad lines, want 1 bad", ids, bad)
			}
			live := r.read("audit.jsonl")
			if short == 0 {
				if !strings.HasPrefix(live, before+"\n{") || len(r.names()) != 1 {
					t.Errorf("want the entry on its own line in the same file: %q", live)
				}
			} else if !strings.HasPrefix(live, "{") || r.read("audit-000001.jsonl") != before {
				t.Errorf("want a rotation, and a new file with no blank line: %q", live)
			}
		})
	}
}

// --- failures (fail open) ----------------------------------------------------

// TestStepFails breaks each step in turn while Shelf runs. The entry that
// meets the failure goes to stdout only, and the next one reaches the file.
func TestStepFails(t *testing.T) {
	for _, c := range []struct {
		step   string
		inFile int
	}{
		{"presync", 0}, {"rename", 0}, {"open", 0}, {"dirsync", 0}, {"prune", 0}, {"write", 0}, {"postsync", 1},
	} {
		t.Run(c.step, func(t *testing.T) {
			// Each entry after the first rotates, and with one file kept each
			// rotation from the second on prunes.
			r := newRig(t).open(state.Options{FileBytes: int64(size(t, entry("a"))), Keep: 1})
			r.write("a")
			r.write("b")
			r.take()
			r.broken = c.step
			r.write("c")
			got := slices.DeleteFunc(summary(r.take()), func(s string) bool { return strings.HasPrefix(s, "INFO audit file deleted") })
			if want := []string{"INFO audit c", failed("c", c.step)}; !slices.Equal(got, want) {
				t.Errorf("stdout lines %q, want %q", got, want)
			}
			r.wantCount("c", c.inFile)
			r.broken = ""
			r.write("d")
			r.wantCount("c", c.inFile) // never sent again
			r.wantCount("d", 1)
			if got := r.names(); len(got) != 2 {
				t.Errorf("files: %q", got)
			}
			for _, l := range r.take() {
				if l["level"] == "ERROR" {
					t.Errorf("after the failure: %v", l)
				}
			}
			wantAppendOnly(t, r)
		})
	}
}

// TestFailedRotationStaysDue: the next entry would fit, and rotates anyway.
func TestFailedRotationStaysDue(t *testing.T) {
	for _, step := range []string{"presync", "rename"} {
		t.Run(step, func(t *testing.T) {
			small := size(t, entry("b"))
			r := newRig(t)
			r.put("audit.jsonl", full(1000-small))
			r.open(state.Options{FileBytes: 1000})
			r.broken = step
			if err := r.w.Write(sized(t, "a", small+1)); err != nil {
				t.Error(err)
			}
			r.broken = ""
			r.write("b")
			if got := r.names(); len(got) != 2 {
				t.Errorf("files: %q", got)
			}
			r.wantLog("INFO audit a", failed("a", step), "INFO audit b")
		})
	}
}

// TestFailedSyncIsRetriedFirst: while the sync after a write keeps failing, no
// more entries go to the file.
func TestFailedSyncIsRetriedFirst(t *testing.T) {
	r := newRig(t).open(state.Options{})
	r.broken = "postsync"
	r.write("a")
	r.write("b")
	r.broken = ""
	r.write("c")
	r.wantLog("INFO audit a", failed("a", "postsync"), "INFO audit b", failed("b", "postsync"), "INFO audit c")
	r.wantCount("a", 1)
	r.wantCount("b", 0)
	r.wantCount("c", 1)
}

func TestRetryAppendsToStrayFile(t *testing.T) {
	r := newRig(t).open(state.Options{FileBytes: int64(size(t, entry("a"))) * 2})
	r.write("a")
	r.write("b")
	r.broken = "open"
	r.write("c")
	r.broken = ""
	r.put("audit.jsonl", "stray, torn")
	r.write("d")
	if live := r.read("audit.jsonl"); !strings.HasPrefix(live, "stray, torn\n{") {
		t.Errorf("live file: %q", live)
	}
	r.wantCount("d", 1)
	r.wantLog("INFO audit a", "INFO audit b", "INFO audit c", failed("c", "open"), "INFO audit d")
}

// TestLiveFileDeleted: the rotation that finds the live file gone fails, and
// the next entry opens a new one.
func TestLiveFileDeleted(t *testing.T) {
	r := newRig(t).open(state.Options{FileBytes: int64(size(t, entry("a")))})
	r.write("a")
	if err := os.Remove(filepath.Join(r.dir, "audit.jsonl")); err != nil {
		t.Fatal(err)
	}
	r.write("b")
	r.write("c")
	r.wantLog("INFO audit a", "INFO audit b", failed("b", "rename"), "INFO audit c")
	r.wantCount("b", 0)
	r.wantCount("c", 1)
	if got := r.names(); !slices.Equal(got, []string{"audit.jsonl"}) {
		t.Errorf("files: %q", got)
	}
}

// TestFirstOpenAfterRotationIsExclusive: a file that appears between the
// rename and the open fails that open, and the retry appends to it.
func TestFirstOpenAfterRotationIsExclusive(t *testing.T) {
	r := newRig(t)
	opens := 0
	r.open(state.Options{FileBytes: int64(size(t, entry("a"))), Fault: func(step string) error {
		if step == "open" {
			if opens++; opens == 2 {
				r.put("audit.jsonl", "stray\n")
			}
		}
		return nil
	}})
	r.write("a")
	r.write("b")
	r.wantLog("INFO audit a", "INFO audit b", failed("b", "open"))
	if got := r.read("audit.jsonl"); got != "stray\n" {
		t.Errorf("live file: %q", got)
	}
}

func TestStdoutFails(t *testing.T) {
	r := newRig(t).open(state.Options{})
	r.stdout.fail = true
	r.write("a")
	r.wantCount("a", 1)
	r.broken = "write"
	if err := r.w.Write(entry("b")); err == nil {
		t.Error("no copy was written, and the action may proceed")
	}
	r.wantCount("b", 0)
}

// --- start and lock ----------------------------------------------------------

func TestStartStepFails(t *testing.T) {
	for _, step := range []string{"dir", "lock", "open", "dirsync", "presync", "rename", "lastbyte", "prune"} {
		t.Run(step, func(t *testing.T) {
			r := newRig(t)
			limit := int64(5000)
			if step == "presync" || step == "rename" {
				limit = 500
			}
			r.put("audit.jsonl", strings.Repeat("x", 500))
			for n := 1; n <= 10; n++ {
				r.put(fmt.Sprintf("audit-%06d.jsonl", n), "x\n")
			}
			r.broken = step
			r.open(state.Options{FileBytes: limit})
			r.wantLog(off(step))
			r.write("a")
			r.wantLog("INFO audit a", failed("a", step))
			if free := lockIsFree(t, r); free != (step == "dir" || step == "lock") {
				t.Errorf("lock free: %t", free)
			}
			r.broken = ""
			r.write("b")
			got := slices.DeleteFunc(summary(r.take()), func(s string) bool { return strings.HasPrefix(s, "INFO audit file deleted") })
			if want := []string{onAgain, "INFO audit b"}; !slices.Equal(got, want) {
				t.Errorf("stdout lines %q, want %q", got, want)
			}
			r.wantCount("a", 0)
			r.wantCount("b", 1)
			if got := r.names(); len(got) != 10 {
				t.Errorf("files: %q", got)
			}
			wantAppendOnly(t, r)
		})
	}
}

func TestUnwritableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	r := newRig(t)
	r.put("lock", "")
	chmod := func(mode fs.FileMode) {
		if err := os.Chmod(r.dir, mode); err != nil {
			t.Fatal(err)
		}
	}
	chmod(0o500)
	t.Cleanup(func() { chmod(0o700) })
	r.open(state.Options{})
	r.write("a")
	r.wantLog(off("open"), "INFO audit a", failed("a", "open"))
	chmod(0o700)
	r.write("b")
	r.wantLog(onAgain, "INFO audit b")
	r.wantCount("b", 1)
}

// TestFolderReplaced: Shelf cannot make the lock file, so the operator deletes
// the folder, and the next entry makes a new one.
func TestFolderReplaced(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	r := newRig(t)
	if err := os.Mkdir(r.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	r.open(state.Options{})
	r.write("a")
	r.wantLog(off("lock"), "INFO audit a", failed("a", "lock"))
	if err := os.Remove(r.dir); err != nil {
		t.Fatal(err)
	}
	r.write("b")
	r.wantLog(onAgain, "INFO audit b")
	r.wantCount("b", 1)
}

func openLock(t *testing.T, r *rig) *os.File {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(r.dir, "lock"), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func lockIsFree(t *testing.T, r *rig) bool {
	t.Helper()
	f := openLock(t, r)
	defer func() { _ = f.Close() }()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

func TestCloseReleasesLock(t *testing.T) {
	r := newRig(t).open(state.Options{})
	r.write("a")
	if lockIsFree(t, r) {
		t.Error("the lock is free while Shelf runs")
	}
	if err := r.w.Close(); err != nil {
		t.Error(err)
	}
	if !lockIsFree(t, r) {
		t.Error("the lock is held after Close")
	}
	r.take()
	r.write("late") // it must not take the lock again
	r.wantLog("INFO audit late", failed("late", "open"))
	if !lockIsFree(t, r) {
		t.Error("a late entry took the lock")
	}
}

// lockHeldElsewhere checks a Shelf on a folder whose lock is held, over a live
// file that it would rotate and rotated files that it would prune.
func lockHeldElsewhere(t *testing.T, r *rig, release func()) {
	t.Helper()
	r.put("audit.jsonl", strings.Repeat("x", 1000))
	for n := 1; n <= 10; n++ {
		r.put(fmt.Sprintf("audit-%06d.jsonl", n), "x\n")
	}
	r.open(state.Options{FileBytes: 1000})
	r.write("a")
	r.write("b")
	r.wantLog(off("lock"), "INFO audit a", failed("a", "lock"), "INFO audit b", failed("b", "lock"))
	if len(r.names()) != 11 || r.read("audit.jsonl") != strings.Repeat("x", 1000) {
		t.Errorf("the audit folder has changed: %q", r.names())
	}
	release()
	r.write("c")
	r.wantLog("INFO audit file deleted audit-000001.jsonl", "INFO audit file deleted audit-000002.jsonl", onAgain, "INFO audit c")
	r.wantCount("c", 1)
}

func TestLockHeldElsewhere(t *testing.T) {
	r := newRig(t)
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f := openLock(t, r)
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	lockHeldElsewhere(t, r, func() { _ = f.Close() })
}

// TestLockHeldByAnotherProcess needs that process, which a Go test may not
// start (INV-02): deploy/ci/check-audit-lock.sh does, and runs this test. The
// process holds the lock in $SHELF_AUDIT_LOCK_DIR/state/audit until it can
// read a line from the pipe "release", and writes one to "released" after.
func TestLockHeldByAnotherProcess(t *testing.T) {
	dir := os.Getenv("SHELF_AUDIT_LOCK_DIR")
	if dir == "" {
		t.Skip("run by deploy/ci/check-audit-lock.sh")
	}
	r := newRig(t)
	r.dir = filepath.Join(dir, "state", "audit")
	lockHeldElsewhere(t, r, func() {
		d, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = d.Close() }()
		if err := d.WriteFile("release", []byte("\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		readIn(t, dir, "released") // blocks until the lock is free
	})
}
