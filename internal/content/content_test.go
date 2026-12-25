package content

import (
	"net/http/httptest"
	"testing"
)

func TestRouteAudit(t *testing.T) {
	for _, err := range Routes().Audit() {
		t.Error(err)
	}
}

func TestEverythingIs404(t *testing.T) {
	h, err := Handler()
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "OPTIONS", "DELETE", "PATCH"} {
		for _, path := range []string{"/", "/healthz", "/static/htmx.min.js", "/f/x", "//x", "/a/../b", "/x/"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
			if rec.Code != 404 || rec.Body.String() != "404 page not found\n" || rec.Header().Get("Location") != "" {
				t.Errorf("%s %s: %d %q", method, path, rec.Code, rec.Body)
			}
		}
	}
}
