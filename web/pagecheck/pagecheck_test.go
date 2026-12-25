package pagecheck

import (
	"strings"
	"testing"
)

const good = `<!DOCTYPE html>
<html lang="en">
<head>
` + HTMXConfig + `
<meta charset="utf-8">
<title>a < b & <b>c</title>
<link rel="stylesheet" href="/static/shelf.css">
<script src="/static/htmx.min.js"></script>
</head>
<body>
<p title="onclick=x > style=y">1 < 2 <3 <a href=/browse/x>x</a><br/></p>
<a href="/browse/a:b?c=javascript:" data-note="javascript:">y</a>
<button hx-headers='{"X-CSRF-Token":"t"}' hx-post="/x" disabled>z</button>
<textarea><script></textarea>
</body>
</html>
`

func TestGoodPage(t *testing.T) {
	if p := Check(good); len(p) != 0 {
		t.Errorf("problems in a good page: %q", p)
	}
}

// TestBadPages proves that the check fails on each I3 case.
func TestBadPages(t *testing.T) {
	replace := func(old, repl string) string {
		if !strings.Contains(good, old) {
			t.Fatalf("the good page lacks %q", old)
		}
		return strings.Replace(good, old, repl, 1)
	}
	inHead := func(extra string) string { return replace("</head>", extra+"</head>") }
	inBody := func(extra string) string { return replace("</body>", extra+"</body>") }

	for name, page := range map[string]string{
		"cross-origin script":           inHead(`<script src="https://cdn.example.com/htmx.min.js"></script>`),
		"protocol-relative script":      inHead(`<script src="//cdn.example.com/x.js"></script>`),
		"relative script":               inHead(`<script src="static/x.js"></script>`),
		"script path escaping static":   inHead(`<script src="/static/../x.js"></script>`),
		"encoded script path":           inHead(`<script src="/static/&#46;&#46;/x.js"></script>`),
		"single-quoted cross-origin":    inHead(`<script src='https://evil.example/x.js'></script>`),
		"unquoted cross-origin":         inHead(`<script src=https://evil.example/x.js></script>`),
		"uppercase cross-origin script": inHead(`<SCRIPT SRC="https://evil.example/x.js"></SCRIPT>`),
		"src in another attribute":      inHead(`<script title=' src="/static/x.js"' src="//evil.example/x.js"></script>`),
		"inline script":                 inBody(`<script>alert(1)</script>`),
		"inline script, odd end tag":    inBody(`<script src="/static/x.js">alert(1)</scripty></script >`),
		"script with src and body":      inBody(`<script src="/static/htmx.min.js">alert(1)</script>`),
		"script with no end":            inBody(`<script src="/static/htmx.min.js">`),
		"stylesheet outside static":     inHead(`<link rel="stylesheet" href="/css/x.css">`),
		"cross-origin stylesheet":       inHead(`<link href="https://cdn.example.com/x.css" rel="stylesheet">`),
		"stylesheet with mixed rel":     inHead(`<link rel="alternate Stylesheet" href="https://x.example/a.css">`),
		"link with an encoded rel":      inHead(`<link rel="&#115;tylesheet" href="https://x.example/a.css">`),
		"link with another rel":         inHead(`<link rel="preconnect" href="https://x.example">`),
		"link with no rel":              inHead(`<link href="https://x.example/a.css">`),
		"link with no href":             inHead(`<link rel="stylesheet">`),
		"inline style element":          inHead(`<style>body{color:red}</style>`),
		"inline style attribute":        inBody(`<p style="color:red">x</p>`),
		"inline event handler":          inBody(`<img src="/static/x.png" onerror="alert(1)">`),
		"handler after a quoted >":      inBody(`<p title=">" onclick="alert(1)">x</p>`),
		"handler with no space":         inBody(`<img src="x"onerror=alert(1)>`),
		"handler after a slash":         inBody(`<img/onerror=alert(1)>`),
		"handler with no value":         inBody(`<p onclick>x</p>`),
		"handler, upper case, spaced":   inBody("<p ONCLICK\n=\n'alert(1)'>x</p>"),
		"attribute set twice":           inBody(`<a href="/x" href="/y">x</a>`),
		"hx-on colon":                   inBody(`<button hx-on:click="alert(1)">x</button>`),
		"hx-on double colon":            inBody(`<button hx-on::after-request="alert(1)">x</button>`),
		"hx-on dash":                    inBody(`<button hx-on-click="alert(1)">x</button>`),
		"data-hx-on":                    inBody(`<button data-hx-on:click="alert(1)">x</button>`),
		"hx-vals with code":             inBody(`<button hx-vals="js:{a:1}">x</button>`),
		"base":                          inHead(`<base href="https://evil.example/">`),
		"iframe":                        inBody(`<iframe src="/x"></iframe>`),
		"object":                        inBody(`<object data="/x"></object>`),
		"embed":                         inBody(`<embed src="/x">`),
		"svg":                           inBody(`<svg><script href="//evil.example"/></svg>`),
		"meta refresh":                  inHead(`<meta http-equiv="refresh" content="0;url=//evil.example">`),
		"javascript link":               inBody(`<a href="javascript:alert(1)">x</a>`),
		"disguised javascript link":     inBody("<a href=' &#74;ava\tscript&colon;alert(1)'>x</a>"),
		"javascript form action":        inBody(`<button formaction="javascript:alert(1)">x</button>`),
		"data link":                     inBody(`<a href="data:text/html,x">x</a>`),
		"javascript in htmx":            inBody(`<a data-hx-get="javascript:alert(1)">x</a>`),
		"comment":                       inBody(`<!-- <p> -->`),
		"bogus comment":                 inBody(`</ ><p onclick=x>`),
		"tag with no end":               good + `<p title="`,
		"missing doctype":               strings.TrimPrefix(good, "<!DOCTYPE html>"),
		"a fragment":                    `<p>x</p>`,
		"empty":                         ``,
		"missing htmx-config":           replace(HTMXConfig, ""),
		"altered htmx-config":           replace(`"allowEval":false`, `"allowEval":true`),
		"htmx-config, extra settings":   replace(`"selfRequestsOnly":true}`, `"selfRequestsOnly":true,"withCredentials":true}`),
		"second htmx-config in body":    inBody(HTMXConfig),
		"second htmx-config in head":    inHead(`<meta name="htmx-config" content='{"allowEval":true}'>`),
		"htmx-config moved to body":     strings.Replace(inBody(HTMXConfig), HTMXConfig, "", 1),
		"htmx-config not first":         strings.Replace(inHead(HTMXConfig), HTMXConfig, "", 1),
		"text before htmx-config":       replace(HTMXConfig, "x"+HTMXConfig),
		"second head":                   inBody(`<head></head>`),
	} {
		if len(Check(page)) == 0 {
			t.Errorf("%s: no problem reported", name)
		}
	}
}
