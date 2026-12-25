// Package audit writes one entry per audited event, to the audit file and to
// stdout (INV-13). docs/audit.md is the contract for the format.
package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/zttimmerman/shelf/internal/state"
)

// timeFormat is RFC 3339 with a fixed width, so times sort as text.
const timeFormat = "2006-01-02T15:04:05.000000Z07:00"

// Entry is one audited event. It has the INV-13 fields and no others, so it
// has no place for a secret (INV-14). The Writer adds the time.
type Entry struct {
	RequestID string `json:"request_id"`
	Subject   string `json:"sub"` // the account's login
	SourceIP  string `json:"source_ip"`
	Action    string `json:"action"`
	Root      string `json:"root"` // the folder's name; empty if the event is about none
	Path      string `json:"path"` // inside Root; empty if the event is about none
	Result    string `json:"result"`
}

// Writer writes entries. It may be used by several goroutines.
type Writer struct {
	file *state.Audit
	log  *slog.Logger
}

// Open opens the audit file in stateDir. It never fails: while the file cannot
// be written, entries go to stdout only. log is Shelf's one stdout logger.
func Open(stateDir string, log *slog.Logger) *Writer {
	return New(state.OpenAudit(stateDir, log), log)
}

// New returns a Writer on an open audit file. The Writer owns file.
func New(file *state.Audit, log *slog.Logger) *Writer {
	return &Writer{file: file, log: log}
}

// Close closes the audit file and releases its lock.
func (w *Writer) Close() error { return w.file.Close() }

// Write writes e to the file and to stdout. It returns nil when the action may
// proceed, which takes one of the two copies. On an error the caller must fail
// the action, since nothing recorded it.
func (w *Writer) Write(e Entry) error {
	now := time.Now().UTC()
	ts := now.Format(timeFormat)

	fileErr := w.file.Append(line(ts, e))

	r := slog.NewRecord(now, slog.LevelInfo, "audit", 0)
	r.AddAttrs(
		slog.String("ts", ts),
		slog.String("request_id", e.RequestID),
		slog.String("sub", e.Subject),
		slog.String("source_ip", e.SourceIP),
		slog.String("action", e.Action),
		slog.String("root", e.Root),
		slog.String("path", e.Path),
		slog.String("result", e.Result),
	)
	// Handle, not the Logger, which drops the handler's error.
	stdoutErr := w.log.Handler().Handle(context.Background(), r)

	if fileErr == nil {
		return nil
	}
	step, cause := "unknown", fileErr
	var se *state.StepError
	if errors.As(fileErr, &se) {
		step, cause = se.Step, se.Err
	}
	w.log.Error("audit file write failed", "request_id", e.RequestID, "step", step, "error", cause.Error())
	if stdoutErr == nil {
		return nil
	}
	return errors.Join(errors.New("audit: no copy of the entry was written"), fileErr, stdoutErr)
}

// line is the file's copy: one JSON object and a newline.
func line(ts string, e Entry) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // as on stdout
	_ = enc.Encode(struct {  // strings into a buffer cannot fail
		Time string `json:"ts"`
		Entry
	}{ts, e})
	return b.Bytes()
}
