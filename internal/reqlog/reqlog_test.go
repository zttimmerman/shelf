package reqlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const secret = "s3cr3t-m4rker"

// leaks returns the log lines that hold any of the secrets.
func leaks(log string, secrets ...string) []string {
	var out []string
	for line := range strings.Lines(log) {
		for _, s := range secrets {
			if strings.Contains(line, s) {
				out = append(out, line)
				break
			}
		}
	}
	return out
}

// lines decodes every log line.
func lines(t *testing.T, log string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(log) {
		m := map[string]any{}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not a JSON line: %q", line)
		}
		out = append(out, m)
	}
	return out
}

func serve(t *testing.T, h http.HandlerFunc) (*httptest.ResponseRecorder, string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x/{name}", h)
	var buf bytes.Buffer
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x/"+secret+"?q="+secret, nil)
	req.Header.Set("Cookie", "__Host-session="+secret)
	req.Header.Set("X-CSRF-Token", secret)
	req.Header.Set("Tailscale-User-Login", secret)
	Middleware(New(&buf), "app", nil, mux).ServeHTTP(rec, req)
	return rec, buf.String()
}

func TestOneLinePerRequest(t *testing.T) {
	cases := []struct {
		name       string
		h          http.HandlerFunc
		status     int
		bytes      int
		level, typ string
	}{
		{"writes nothing", func(http.ResponseWriter, *http.Request) {}, 200, 0, "INFO", ""},
		{"writes a body", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("x"))
			_, _ = io.WriteString(w, "yz")
		}, 200, 3, "INFO", ""},
		{"sets a status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(418) }, 418, 0, "INFO", ""},
		{"sends an interim status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(103); w.WriteHeader(204) }, 204, 0, "INFO", ""},
		{"panics with a string", func(http.ResponseWriter, *http.Request) { panic(secret) }, 500, -1, "ERROR", "string"},
		{"panics with an error", func(http.ResponseWriter, *http.Request) { panic(errors.New(secret)) }, 500, -1, "ERROR", "*errors.errorString"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var id string
			rec, log := serve(t, func(w http.ResponseWriter, r *http.Request) {
				id = ID(r.Context())
				c.h(w, r)
			})
			got := lines(t, log)
			if len(got) != 1 {
				t.Fatalf("%d log lines, want 1: %s", len(got), log)
			}
			l := got[0]
			if id == "" || l["request_id"] != id || l["route"] != "GET /x/{name}" || l["listener"] != "app" ||
				l["status"] != float64(c.status) || l["level"] != c.level {
				t.Errorf("unexpected line: %s", log)
			}
			if _, ok := l["duration_ms"].(float64); !ok {
				t.Errorf("no duration: %s", log)
			}
			if typ, _ := l["panic_type"].(string); typ != c.typ {
				t.Errorf("panic_type %q, want %q", typ, c.typ)
			}
			want := float64(c.bytes)
			if c.bytes < 0 { // the error answer, which holds the ID
				want = float64(rec.Body.Len())
			}
			if l["bytes"] != want {
				t.Errorf("bytes %v, want %v", l["bytes"], want)
			}
			ts, _ := l["time"].(string)
			if _, err := time.Parse(time.RFC3339, ts); err != nil || !strings.HasSuffix(ts, "Z") {
				t.Errorf("time %q is not RFC 3339 UTC", ts)
			}
			if bad := leaks(log, secret); len(bad) > 0 {
				t.Errorf("log holds a secret: %q", bad)
			}
			if rec.Code == 500 && (!strings.Contains(rec.Body.String(), id) || strings.Contains(rec.Body.String(), secret)) {
				t.Errorf("500 body %q must hold the request ID and not the panic", rec.Body)
			}
		})
	}
}

// TestPanicAfterResponseStarted wants the connection cut, so the client cannot
// take half a response for a whole one.
func TestPanicAfterResponseStarted(t *testing.T) {
	for name, begin := range map[string]func(http.ResponseWriter) error{
		"write": func(w http.ResponseWriter) error { _, err := w.Write([]byte("half")); return err },
		"flush": func(w http.ResponseWriter) error { return http.NewResponseController(w).Flush() },
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			h := Middleware(New(&buf), "app", nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if err := begin(w); err != nil {
					t.Error(err)
				}
				panic(secret)
			}))
			rec := httptest.NewRecorder()
			defer func() {
				if v := recover(); v != http.ErrAbortHandler {
					t.Errorf("recovered %v, want ErrAbortHandler", v)
				}
				if l := lines(t, buf.String()); len(l) != 1 || l[0]["status"] != float64(200) || l[0]["bytes"] != float64(rec.Body.Len()) || l[0]["panic_type"] != "string" || len(leaks(buf.String(), secret)) > 0 {
					t.Errorf("unexpected log: %s", &buf)
				}
				if strings.Contains(rec.Body.String(), "Request ID") {
					t.Errorf("an error body was added to a started response: %q", rec.Body)
				}
			}()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		})
	}
}

// TestBytesOfHead: net/http takes a handler's body for a HEAD request and sends
// none of it, so the log says 0. A write that fails counts what it sent.
func TestBytesOfHead(t *testing.T) {
	var buf bytes.Buffer
	srv := httptest.NewServer(Middleware(New(&buf), "app", nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "hello")
	})))
	defer srv.Close()
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequest(method, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	srv.Close() // both lines are written by now
	Middleware(New(&buf), "app", nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "hello")
	})).ServeHTTP(half{httptest.NewRecorder()}, httptest.NewRequest(http.MethodGet, "/", nil))
	var got []any
	for _, l := range lines(t, buf.String()) {
		got = append(got, l["bytes"])
	}
	if !slices.Equal(got, []any{0.0, 5.0, 2.0}) {
		t.Errorf("bytes %v, want 0 for HEAD, 5 for GET and 2 for a write cut short", got)
	}
}

// half is a connection that breaks in the middle of a write.
type half struct{ http.ResponseWriter }

func (h half) Write(b []byte) (int, error) { return len(b) / 2, errors.New("broken pipe") }

func TestUnmatchedRouteAndClientID(t *testing.T) {
	var buf bytes.Buffer
	req := httptest.NewRequest(http.MethodGet, "/"+secret, nil)
	req.Header.Set("X-Request-Id", secret)
	Middleware(New(&buf), "files", nil, http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), req)
	if l := lines(t, buf.String()); l[0]["route"] != "unmatched" || len(leaks(buf.String(), secret)) > 0 {
		t.Errorf("unexpected log: %s", &buf)
	}
}

func TestResponseControllerReachesWriter(t *testing.T) {
	_, _ = serve(t, func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("flush: %v", err)
		}
	})
}

func TestServerErrorLogCutsPanics(t *testing.T) {
	var buf bytes.Buffer
	l := ServerErrorLog(New(&buf), "app")
	l.Printf("http: panic serving 127.0.0.1:1: %s\ngoroutine 1", secret)
	l.Print("http: Accept error: too many open files")
	got := lines(t, buf.String())
	if len(got) != 2 || len(leaks(buf.String(), secret)) > 0 || !strings.Contains(buf.String(), "too many open files") {
		t.Errorf("unexpected log: %s", &buf)
	}
}

// TestLeaksFindsALeak proves the scrubbing checks above can fail.
func TestLeaksFindsALeak(t *testing.T) {
	var buf bytes.Buffer
	New(&buf).Info("request", "cookie", "__Host-session="+secret)
	if len(leaks(buf.String(), secret)) != 1 {
		t.Error("a cookie value in a log line was not found")
	}
}

// TestErrorPage checks that Error and a panic send the listener's page, and
// plain text if the page fails.
func TestErrorPage(t *testing.T) {
	good := func(w http.ResponseWriter, status int, id string) error {
		w.WriteHeader(status)
		_, err := w.Write([]byte("page " + id))
		return err
	}
	bad := func(http.ResponseWriter, int, string) error { return errors.New(secret) }
	for _, c := range []struct {
		name   string
		page   ErrorPage
		h      http.HandlerFunc
		status int
		body   string // before the request ID
	}{
		{"error", good, func(w http.ResponseWriter, r *http.Request) { Error(w, r, 404) }, 404, "page "},
		{"panic", good, func(http.ResponseWriter, *http.Request) { panic(secret) }, 500, "page "},
		{"failing page", bad, func(w http.ResponseWriter, r *http.Request) { Error(w, r, 404) }, 404, "Not Found\nRequest ID: "},
		{"failing page on a panic", bad, func(http.ResponseWriter, *http.Request) { panic(secret) }, 500, "Internal Server Error\nRequest ID: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			var id string
			rec := httptest.NewRecorder()
			Middleware(New(&bytes.Buffer{}), "app", c.page, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				id = ID(r.Context())
				w.Header().Set("Content-Length", "3")
				w.Header().Set("Etag", secret)
				c.h(w, r)
			})).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if got := strings.TrimSpace(rec.Body.String()); rec.Code != c.status || id == "" || got != c.body+id {
				t.Errorf("%d %q", rec.Code, got)
			}
			if rec.Header().Get("Content-Length") != "" || rec.Header().Get("Etag") != "" {
				t.Errorf("headers of the body that was not sent: %v", rec.Header())
			}
		})
	}
}
