// Package reqlog gives both listeners their JSON logger, request IDs, the one
// log line per request and panic recovery.
//
// Log lines never hold a request's path, query, headers or method, nor a
// panic's value: any of them can carry a secret (INV-14).
package reqlog

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"time"
)

// New returns a logger that writes JSON lines to w, with RFC 3339 UTC times.
func New(w io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
				a.Value = slog.TimeValue(a.Value.Time().UTC())
			}
			return a
		},
	}))
}

type idKey struct{}

// ID returns the request's ID, or "" outside Middleware.
func ID(ctx context.Context) string {
	id, _ := ctx.Value(idKey{}).(string)
	return id
}

// Error answers with the status text and the request ID, and nothing else
// about what went wrong.
func Error(w http.ResponseWriter, r *http.Request, status int) {
	http.Error(w, http.StatusText(status)+"\nRequest ID: "+ID(r.Context()), status)
}

// Middleware gives each request an ID, logs one line when it finishes, and
// turns a panic into a 500. The ID is always Shelf's own, never the client's.
func Middleware(logger *slog.Logger, listener string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := rand.Text()
		// ServeMux sets Pattern on the request it is given, so r must be the
		// same request that next receives.
		r = r.WithContext(context.WithValue(r.Context(), idKey{}, id))
		rec := &recorder{ResponseWriter: w}

		defer func() {
			v := recover()
			abort := v != nil && (v == http.ErrAbortHandler || rec.status != 0)
			if v != nil && !abort {
				Error(rec, r, http.StatusInternalServerError)
			}
			status := rec.status
			if status == 0 && !abort {
				status = http.StatusOK // net/http sends 200 for a handler that wrote nothing
			}
			route := r.Pattern
			if route == "" {
				route = "unmatched"
			}
			attrs := []slog.Attr{
				slog.String("request_id", id),
				slog.String("listener", listener),
				slog.String("route", route),
				slog.Int("status", status),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			}
			level := slog.LevelInfo
			if v != nil {
				level = slog.LevelError
				attrs = append(attrs, slog.String("panic_type", fmt.Sprintf("%T", v)))
			}
			logger.LogAttrs(context.WithoutCancel(r.Context()), level, "request", attrs...)
			if abort {
				// The response has started or the handler asked to abort: close
				// the connection so the client cannot take it for complete.
				panic(http.ErrAbortHandler)
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// recorder notes the status. Unwrap lets http.ResponseController reach the
// real writer.
type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// FlushError is what http.ResponseController calls to flush. A flush starts the
// response with 200 if no status was sent, so it is noted here.
func (r *recorder) FlushError() error {
	err := http.NewResponseController(r.ResponseWriter).Flush()
	if r.status == 0 && !errors.Is(err, http.ErrNotSupported) {
		r.status = http.StatusOK
	}
	return err
}

// ServerErrorLog is for http.Server.ErrorLog, which is plain text on stderr
// by default. A panic report holds the panic's value, so it is cut.
func ServerErrorLog(logger *slog.Logger, listener string) *log.Logger {
	return log.New(errorWriter{logger, listener}, "", 0)
}

type errorWriter struct {
	logger   *slog.Logger
	listener string
}

func (e errorWriter) Write(b []byte) (int, error) {
	msg := string(bytes.TrimSpace(b))
	if bytes.Contains(b, []byte("panic")) {
		msg = "http: panic outside a request handler"
	}
	e.logger.Warn("http server", "listener", e.listener, "error", msg)
	return len(b), nil
}
