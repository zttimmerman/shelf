package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// htmxConfigMeta is the exact tag from the htmx pin ADR, section "Settings
// for the INV-06 CSP".
const htmxConfigMeta = `<meta name="htmx-config" content='{"includeIndicatorStyles":false,"allowEval":false,"allowScriptTags":false,"historyCacheSize":0,"selfRequestsOnly":true}'>`

// The two indicator rules from the htmx pin ADR.
var indicatorRules = []string{
	`.htmx-indicator{opacity:0;visibility:hidden}`,
	`.htmx-request .htmx-indicator,.htmx-request.htmx-indicator{opacity:1;visibility:visible;transition:opacity 200ms ease-in}`,
}

var (
	headRe       = regexp.MustCompile(`(?is)<head\b[^>]*>(.*?)</head\s*>`)
	headOpenRe   = regexp.MustCompile(`(?i)<head\b`)
	scriptOpenRe = regexp.MustCompile(`(?is)<script\b([^>]*)>`)
	scriptBodyRe = regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script\s*>`)
	linkRe       = regexp.MustCompile(`(?is)<link\b([^>]*)>`)
	styleTagRe   = regexp.MustCompile(`(?i)<style\b`)
	tagRe        = regexp.MustCompile(`(?s)<[a-zA-Z][^>]*>`)
	styleAttrRe  = regexp.MustCompile(`(?i)\sstyle\s*=`)
	onAttrRe     = regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	// hx-on:*, hx-on::*, hx-on-* and data-hx-on* run inline code; the htmx pin
	// ADR bans them.
	hxOnAttrRe   = regexp.MustCompile(`(?i)\s(data-)?hx-on([:-][^\s=>]*)?\s*=`)
	metaConfigRe = regexp.MustCompile(`(?i)<meta\b[^>]*name\s*=\s*["']?htmx-config`)
	// staticURLRe is a same-origin path to one file directly under /static/.
	staticURLRe = regexp.MustCompile(`^/static/[A-Za-z0-9_-][A-Za-z0-9._-]*$`)
)

// attr returns the value of the named attribute in a tag's attribute text.
func attr(attrs, name string) (string, bool) {
	re := regexp.MustCompile(`(?is)(?:^|\s)` + regexp.QuoteMeta(name) + `\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	m := re.FindStringSubmatch(attrs)
	if m == nil {
		return "", false
	}
	return m[1] + m[2] + m[3], true
}

// checkPage returns every way a rendered page breaks the I3 rules from the
// htmx pin ADR and INV-06: scripts and stylesheets only from /static/, no
// inline script or style, and the exact htmx-config tag once in <head>.
func checkPage(html string) []string {
	var problems []string

	for _, m := range scriptOpenRe.FindAllStringSubmatch(html, -1) {
		src, ok := attr(m[1], "src")
		switch {
		case !ok:
			problems = append(problems, "inline <script> without src")
		case !staticURLRe.MatchString(src):
			problems = append(problems, "script src not under /static/: "+src)
		}
	}
	for _, m := range scriptBodyRe.FindAllStringSubmatch(html, -1) {
		if strings.TrimSpace(m[1]) != "" {
			problems = append(problems, "<script> with inline body")
		}
	}
	for _, m := range linkRe.FindAllStringSubmatch(html, -1) {
		rel, _ := attr(m[1], "rel")
		isStyle := false
		for _, tok := range strings.Fields(strings.ToLower(rel)) {
			if tok == "stylesheet" || tok == "preload" || tok == "modulepreload" {
				isStyle = true
			}
		}
		if !isStyle {
			continue
		}
		if href, _ := attr(m[1], "href"); !staticURLRe.MatchString(href) {
			problems = append(problems, "stylesheet href not under /static/: "+href)
		}
	}
	if styleTagRe.MatchString(html) {
		problems = append(problems, "inline <style> element")
	}
	for _, tag := range tagRe.FindAllString(html, -1) {
		if styleAttrRe.MatchString(tag) {
			problems = append(problems, "inline style attribute: "+tag)
		}
		if onAttrRe.MatchString(tag) {
			problems = append(problems, "inline event handler attribute: "+tag)
		}
		if hxOnAttrRe.MatchString(tag) {
			problems = append(problems, "htmx hx-on attribute: "+tag)
		}
	}

	heads := headRe.FindAllStringSubmatch(html, -1)
	if len(heads) != 1 || len(headOpenRe.FindAllString(html, -1)) != 1 {
		problems = append(problems, "page must have exactly one <head>")
	}
	if n := len(metaConfigRe.FindAllString(html, -1)); n != 1 {
		problems = append(problems, "page must have exactly one htmx-config meta tag")
	}
	if strings.Count(html, htmxConfigMeta) != 1 || len(heads) != 1 || !strings.Contains(heads[0][1], htmxConfigMeta) {
		problems = append(problems, "the htmx pin ADR's exact htmx-config meta tag is not in <head>")
	}
	return problems
}

func renderBase(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := render(&buf, baseTmpl, nil); err != nil {
		t.Fatalf("render base: %v", err)
	}
	return buf.String()
}

func TestBaseAndEveryPagePassPageCheck(t *testing.T) {
	if p := checkPage(renderBase(t)); len(p) != 0 {
		t.Errorf("base template: %q", p)
	}
	for _, name := range Pages() {
		var buf bytes.Buffer
		if err := RenderPage(&buf, name, nil); err != nil {
			t.Errorf("render %s: %v", name, err)
			continue
		}
		if p := checkPage(buf.String()); len(p) != 0 {
			t.Errorf("page %s: %q", name, p)
		}
	}
}

func TestBaseLoadsPinnedFiles(t *testing.T) {
	html := renderBase(t)
	for _, want := range []string{
		`<link rel="stylesheet" href="/static/shelf.css">`,
		`<script src="/static/htmx.min.js"></script>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("base template lacks %s", want)
		}
	}
	head := headRe.FindStringSubmatch(html)
	if head == nil || !strings.HasPrefix(strings.TrimSpace(head[1]), htmxConfigMeta) {
		t.Errorf("htmx-config meta tag is not first in <head>")
	}
}

func TestRenderPageUnknown(t *testing.T) {
	if err := RenderPage(&bytes.Buffer{}, "no-such-page", nil); err == nil {
		t.Fatal("RenderPage of an unknown page returned nil error")
	}
}

// TestCheckPageRejectsBadPages proves the page check fails on each I3 case.
func TestCheckPageRejectsBadPages(t *testing.T) {
	good := renderBase(t)
	inHead := func(extra string) string { return strings.Replace(good, "</head>", extra+"</head>", 1) }
	inBody := func(extra string) string { return strings.Replace(good, "</body>", extra+"</body>", 1) }

	cases := map[string]string{
		"cross-origin script":             inHead(`<script src="https://cdn.example.com/htmx.min.js"></script>`),
		"protocol-relative script":        inHead(`<script src="//cdn.example.com/x.js"></script>`),
		"relative script":                 inHead(`<script src="static/x.js"></script>`),
		"script path escaping static":     inHead(`<script src="/static/../x.js"></script>`),
		"single-quoted cross-origin":      inHead(`<script src='https://evil.example/x.js'></script>`),
		"uppercase cross-origin script":   inHead(`<SCRIPT SRC="https://evil.example/x.js"></SCRIPT>`),
		"inline script":                   inBody(`<script>alert(1)</script>`),
		"script with src and body":        inBody(`<script src="/static/htmx.min.js">alert(1)</script>`),
		"stylesheet outside static":       inHead(`<link rel="stylesheet" href="/css/x.css">`),
		"cross-origin stylesheet":         inHead(`<link href="https://cdn.example.com/x.css" rel="stylesheet">`),
		"stylesheet with mixed rel":       inHead(`<link rel="alternate Stylesheet" href="https://x.example/a.css">`),
		"inline style element":            inHead(`<style>body{color:red}</style>`),
		"inline style attribute":          inBody(`<p style="color:red">x</p>`),
		"inline event handler":            inBody(`<img src="/static/x.png" onerror="alert(1)">`),
		"hx-on colon":                     inBody(`<button hx-on:click="alert(1)">x</button>`),
		"hx-on double colon":              inBody(`<button hx-on::after-request="alert(1)">x</button>`),
		"hx-on dash":                      inBody(`<button hx-on-click="alert(1)">x</button>`),
		"data-hx-on":                      inBody(`<button data-hx-on:click="alert(1)">x</button>`),
		"missing htmx-config":             strings.Replace(good, htmxConfigMeta, "", 1),
		"altered htmx-config":             strings.Replace(good, `"allowEval":false`, `"allowEval":true`, 1),
		"htmx-config with extra settings": strings.Replace(good, `"selfRequestsOnly":true}`, `"selfRequestsOnly":true,"withCredentials":true}`, 1),
		"htmx-config outside head":        inBody(htmxConfigMeta),
		"second htmx-config in head":      inHead(`<meta name="htmx-config" content='{"allowEval":true}'>`),
		"htmx-config moved to body":       strings.Replace(inBody(htmxConfigMeta), htmxConfigMeta, "", 1),
	}
	if p := checkPage(good); len(p) != 0 {
		t.Fatalf("good page reported problems: %q", p)
	}
	for name, html := range cases {
		if p := checkPage(html); len(p) == 0 {
			t.Errorf("%s: page check reported no problem", name)
		}
	}
}

func TestStaticHandler(t *testing.T) {
	h := StaticHandler()
	js, _ := staticFS.ReadFile("static/htmx.min.js")
	css, _ := staticFS.ReadFile("static/shelf.css")

	ok := []struct {
		method, path, ctype string
		body                []byte
	}{
		{http.MethodGet, "/static/htmx.min.js", "text/javascript; charset=utf-8", js},
		{http.MethodGet, "/static/shelf.css", "text/css; charset=utf-8", css},
		{http.MethodHead, "/static/htmx.min.js", "text/javascript; charset=utf-8", nil},
	}
	for _, c := range ok {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s: status %d, want 200", c.method, c.path, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != c.ctype {
			t.Errorf("%s %s: Content-Type %q, want %q", c.method, c.path, got, c.ctype)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s %s: X-Content-Type-Options %q, want nosniff", c.method, c.path, got)
		}
		if !bytes.Equal(rec.Body.Bytes(), c.body) {
			t.Errorf("%s %s: body differs from the embedded file", c.method, c.path)
		}
	}

	for _, rule := range indicatorRules {
		if !bytes.Contains(css, []byte(rule)) {
			t.Errorf("shelf.css lacks the indicator rule %s", rule)
		}
	}

	bad := []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/static/nope.js", http.StatusNotFound},
		{http.MethodGet, "/static/", http.StatusNotFound},
		{http.MethodGet, "/static/../x", http.StatusNotFound},
		{http.MethodGet, "/static/%2e%2e/x", http.StatusNotFound},
		{http.MethodGet, "/static/./htmx.min.js", http.StatusNotFound},
		{http.MethodGet, "/static//htmx.min.js", http.StatusNotFound},
		{http.MethodGet, "/static/HTMX.MIN.JS", http.StatusNotFound},
		{http.MethodGet, "/htmx.min.js", http.StatusNotFound},
		{http.MethodGet, "/static/templates/base.html", http.StatusNotFound},
		{http.MethodPost, "/static/htmx.min.js", http.StatusMethodNotAllowed},
		{http.MethodPut, "/static/shelf.css", http.StatusMethodNotAllowed},
		{http.MethodDelete, "/static/nope.js", http.StatusMethodNotAllowed},
	}
	for _, c := range bad {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.status {
			t.Errorf("%s %s: status %d, want %d", c.method, c.path, rec.Code, c.status)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s %s: X-Content-Type-Options %q, want nosniff", c.method, c.path, got)
		}
		if c.status == http.StatusMethodNotAllowed && rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s %s: Allow %q, want GET, HEAD", c.method, c.path, rec.Header().Get("Allow"))
		}
	}
}

func TestStaticTypesCoverEveryEmbeddedFile(t *testing.T) {
	if len(staticFiles) < 2 {
		t.Fatalf("expected htmx.min.js and shelf.css, got %d static files", len(staticFiles))
	}
	for name, f := range staticFiles {
		if f.contentType == "" {
			t.Errorf("static/%s has no content type", name)
		}
	}
}
