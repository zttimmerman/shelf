// Package web holds Shelf's embedded front end: the pinned htmx file and the
// stylesheet under static/, and the html/template pages under templates/.
//
// Static files are served by StaticHandler, never by http.FileServer (INV-01).
// Every app page is the base template plus one page file, rendered with
// html/template only (INV-06).
package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
)

var (
	// staticFS holds the files served under /static/. The htmx pin test hashes
	// these embedded bytes, so it checks exactly what the binary serves.
	//
	//go:embed static
	staticFS embed.FS

	//go:embed templates
	templateFS embed.FS
)

// StaticPrefix is the URL path prefix of every static file.
const StaticPrefix = "/static/"

// staticTypes is the fixed extension to Content-Type map. An embedded file
// with any other extension stops the program at init, so nothing is ever
// served with a guessed type.
var staticTypes = map[string]string{
	".js":  "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8",
}

type staticFile struct {
	body        []byte
	contentType string
}

var (
	staticFiles = mustLoadStatic()
	baseTmpl    = template.Must(template.New("base.html").ParseFS(templateFS, "templates/base.html"))
	pages       = mustLoadPages()
)

// mustLoadStatic builds the exact-name lookup table from the embedded static/
// directory. It holds files only; there are no subdirectories to serve.
func mustLoadStatic() map[string]staticFile {
	entries, err := fs.ReadDir(staticFS, "static")
	if err != nil {
		panic(fmt.Sprintf("web: read embedded static dir: %v", err))
	}
	files := make(map[string]staticFile, len(entries))
	for _, e := range entries {
		if !e.Type().IsRegular() {
			panic(fmt.Sprintf("web: static/%s is not a regular file", e.Name()))
		}
		ct, ok := staticTypes[path.Ext(e.Name())]
		if !ok {
			panic(fmt.Sprintf("web: static/%s has no fixed content type", e.Name()))
		}
		b, err := staticFS.ReadFile("static/" + e.Name())
		if err != nil {
			panic(fmt.Sprintf("web: read static/%s: %v", e.Name(), err))
		}
		files[e.Name()] = staticFile{body: b, contentType: ct}
	}
	return files
}

// mustLoadPages builds one template set per templates/pages/*.html file: a
// clone of the base template with that page's blocks parsed into it.
func mustLoadPages() map[string]*template.Template {
	names, err := fs.Glob(templateFS, "templates/pages/*.html")
	if err != nil {
		panic(fmt.Sprintf("web: glob pages: %v", err))
	}
	out := make(map[string]*template.Template, len(names))
	for _, n := range names {
		t := template.Must(template.Must(baseTmpl.Clone()).ParseFS(templateFS, n))
		out[strings.TrimSuffix(path.Base(n), ".html")] = t
	}
	return out
}

// StaticHandler serves the embedded static files. It looks a request up by
// exact name after the /static/ prefix; anything else is 404. Only GET and
// HEAD are allowed. Every response carries X-Content-Type-Options: nosniff.
func StaticHandler() http.Handler {
	return http.HandlerFunc(serveStatic)
}

func serveStatic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, StaticPrefix)
	f, found := staticFiles[name]
	if !ok || !found {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Content-Length", strconv.Itoa(len(f.body)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(f.body) // a write error means the client went away; nothing to do
}

// Pages lists the names of the app pages, sorted.
func Pages() []string {
	names := make([]string, 0, len(pages))
	for n := range pages {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// RenderPage renders the named page into w. The page is rendered into a
// buffer first, so a template error never sends half a page.
func RenderPage(w io.Writer, name string, data any) error {
	t, ok := pages[name]
	if !ok {
		return fmt.Errorf("web: unknown page %q", name)
	}
	return render(w, t, data)
}

func render(w io.Writer, t *template.Template, data any) error {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base.html", data); err != nil {
		return fmt.Errorf("web: render: %w", err)
	}
	_, err := buf.WriteTo(w)
	return err
}
