// Package pagecheck checks a rendered app page against INV-06 and the htmx pin
// ADR (threat I3). Only tests use it.
//
// It splits the page into tags as a browser does, quoted attribute values
// included. What would need more of a browser's parser to read safely, such as
// comments, embedded documents and SVG, is a problem in itself.
package pagecheck

import (
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
)

// HTMXConfig is the exact tag from the htmx pin ADR, section "Settings for the
// INV-06 CSP".
const HTMXConfig = `<meta name="htmx-config" content='{"includeIndicatorStyles":false,"allowEval":false,"allowScriptTags":false,"historyCacheSize":0,"selfRequestsOnly":true}'>`

const doctype = "<!DOCTYPE html>"

// staticURL is a same-origin path to one file directly under /static/.
var staticURL = regexp.MustCompile(`^/static/[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// banned elements either load or run something the page rules cannot see, or
// hold content that a browser reads by other rules.
var banned = []string{
	"base", "iframe", "frame", "frameset", "object", "embed", "applet", "style", "svg", "math",
	"noscript", "noembed", "noframes", "xmp", "plaintext",
}

// urlAttrs are the attributes a browser or htmx reads as a URL.
var urlAttrs = []string{
	"href", "src", "srcset", "action", "formaction", "data", "poster", "background", "cite", "ping", "xlink:href",
	"hx-get", "hx-post", "hx-put", "hx-patch", "hx-delete", "hx-push-url", "hx-replace-url",
}

type attr struct{ name, value string }

type tag struct {
	name   string // lower case, with a leading / for an end tag
	attrs  []attr
	raw    string // the tag as written
	before string // the text between the last tag and this one
}

func (t tag) attr(name string) (string, bool) {
	for _, a := range t.attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

// Check returns every problem found in the page. There are none in a good one.
func Check(page string) []string {
	var problems []string
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	rest, ok := strings.CutPrefix(page, doctype)
	if !ok {
		bad("the page does not start with %s", doctype)
	}
	tags, err := split(rest)
	if err != nil {
		bad("%v", err)
	}

	heads, configs := 0, 0
	for i, t := range tags {
		if strings.HasPrefix(t.name, "/") {
			continue
		}
		if slices.Contains(banned, t.name) {
			bad("<%s> element", t.name)
		}
		for j, a := range t.attrs {
			if slices.ContainsFunc(t.attrs[:j], func(b attr) bool { return b.name == a.name }) {
				bad("attribute set twice: %s", t.raw)
			}
			checkAttr(t, a, bad)
		}
		switch t.name {
		case "head":
			heads++
		case "script":
			if src, _ := t.attr("src"); !staticURL.MatchString(src) {
				bad("<script> with no src under /static/: %s", t.raw)
			}
			// split makes the end tag the next one.
			if i+1 < len(tags) && strings.TrimSpace(tags[i+1].before) != "" {
				bad("<script> with inline code")
			}
		case "link":
			if href, _ := t.attr("href"); !staticURL.MatchString(href) {
				bad("<link> with no href under /static/: %s", t.raw)
			}
		case "meta":
			if _, ok := t.attr("http-equiv"); ok {
				bad("<meta http-equiv>: %s", t.raw)
			}
			if name, _ := t.attr("name"); strings.EqualFold(name, "htmx-config") {
				configs++
			}
		}
	}

	if heads != 1 {
		bad("%d <head> tags, want 1", heads)
	}
	if configs != 1 {
		bad("%d htmx-config tags, want 1", configs)
	}
	if len(tags) < 3 || tags[0].name != "html" || tags[1].name != "head" || tags[2].raw != HTMXConfig ||
		strings.TrimSpace(tags[0].before+tags[1].before+tags[2].before) != "" {
		bad("the page does not start with <html>, <head> and the htmx pin ADR's exact htmx-config tag")
	}
	return problems
}

func checkAttr(t tag, a attr, bad func(string, ...any)) {
	name := strings.TrimPrefix(a.name, "data-")
	switch {
	case a.name == "style":
		bad("inline style attribute: %s", t.raw)
	case a.name == "srcdoc":
		bad("srcdoc attribute: %s", t.raw)
	case strings.HasPrefix(a.name, "on"):
		bad("inline event handler attribute: %s", t.raw)
	case strings.HasPrefix(name, "hx-on"):
		bad("htmx hx-on attribute: %s", t.raw)
	}
	scheme, _, ok := strings.Cut(squash(a.value), ":")
	if !ok {
		return
	}
	switch {
	case slices.Contains(urlAttrs, a.name) || slices.Contains(urlAttrs, name):
		if scheme == "javascript" || scheme == "vbscript" || scheme == "data" {
			bad("script URL: %s", t.raw)
		}
	case strings.HasPrefix(name, "hx-"):
		if scheme == "javascript" || scheme == "js" { // htmx evaluates the rest
			bad("htmx attribute with code: %s", t.raw)
		}
	}
}

// squash lower-cases a URL and drops the characters a browser ignores before
// or inside its scheme.
func squash(v string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, v))
}

func isSpace(c byte) bool  { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// split returns the page's tags in order, by the rules of the HTML standard's
// tokenizer. It stops with an error at markup it does not read: a comment, a
// second doctype, or a tag or element that never ends.
func split(page string) ([]tag, error) {
	var tags []tag
	for pos, text := 0, 0; ; {
		i := strings.IndexByte(page[pos:], '<')
		if i < 0 {
			return tags, nil
		}
		start := pos + i
		pos = start + 1
		end := pos < len(page) && page[pos] == '/'
		if end {
			pos++
		}
		if pos == len(page) || !isLetter(page[pos]) {
			if end || (pos < len(page) && (page[pos] == '!' || page[pos] == '?')) {
				return tags, fmt.Errorf("a comment or other markup declaration")
			}
			continue // plain text
		}
		t, next, ok := readTag(page, pos)
		if !ok {
			return tags, fmt.Errorf("a tag that never ends: %.60s", page[start:])
		}
		if end {
			t.name = "/" + t.name
		}
		t.raw, t.before = page[start:next], page[text:start]
		tags = append(tags, t)
		pos, text = next, next

		// Only their own end tag ends these.
		if t.name == "script" || t.name == "title" || t.name == "textarea" {
			j := endTag(page[pos:], t.name)
			if j < 0 {
				return tags, fmt.Errorf("<%s> never ends", t.name)
			}
			pos += j
		}
	}
}

// endTag returns where the end tag for name starts, or -1.
func endTag(s, name string) int {
	for i := 0; ; i++ {
		j := strings.Index(s[i:], "</")
		if j < 0 {
			return -1
		}
		i += j
		after := i + 2 + len(name)
		if after >= len(s) {
			return -1
		}
		if c := s[after]; strings.EqualFold(s[i+2:after], name) && (isSpace(c) || c == '/' || c == '>') {
			return i
		}
	}
}

// readTag reads a tag from its name on, and returns the position after its >.
func readTag(s string, pos int) (tag, int, bool) {
	// until returns the text from pos to the first byte that stop accepts.
	until := func(stop func(byte) bool) string {
		start := pos
		for pos < len(s) && !stop(s[pos]) {
			pos++
		}
		return s[start:pos]
	}
	space := func() { until(func(c byte) bool { return !isSpace(c) }) }

	t := tag{name: strings.ToLower(until(func(c byte) bool { return isSpace(c) || c == '/' || c == '>' }))}
	for {
		until(func(c byte) bool { return !isSpace(c) && c != '/' })
		if pos == len(s) {
			return t, pos, false
		}
		if s[pos] == '>' {
			return t, pos + 1, true
		}
		// A leading = is part of the name.
		first := true
		a := attr{name: strings.ToLower(until(func(c byte) bool {
			was := first
			first = false
			return isSpace(c) || c == '/' || c == '>' || (c == '=' && !was)
		}))}
		space()
		if pos < len(s) && s[pos] == '=' {
			pos++
			space()
			if pos == len(s) {
				return t, pos, false
			}
			if q := s[pos]; q == '"' || q == '\'' {
				pos++
				a.value = until(func(c byte) bool { return c == q })
				if pos == len(s) {
					return t, pos, false
				}
				pos++
			} else {
				a.value = until(func(c byte) bool { return isSpace(c) || c == '>' })
			}
			a.value = html.UnescapeString(a.value)
		}
		t.attrs = append(t.attrs, a)
	}
}
