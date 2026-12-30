// Package web holds Shelf's embedded front end: the pinned htmx file, the
// script and the stylesheet under static/, and the html/template pages under
// templates/.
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
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/zttimmerman/shelf/internal/reqlog"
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
// HEAD are allowed. Errors go through reqlog.Error. Every response carries X-Content-Type-Options: nosniff.
func StaticHandler() http.Handler {
	return http.HandlerFunc(serveStatic)
}

func serveStatic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		reqlog.Error(w, r, http.StatusMethodNotAllowed)
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, StaticPrefix)
	f, found := staticFiles[name]
	if !ok || !found {
		reqlog.Error(w, r, http.StatusNotFound)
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

// The pages, and the data each one takes.
const (
	PageHome   = "home"   // HomeData
	PageFolder = "folder" // FolderData
	PageSearch = "search" // SearchData
	PageView   = "view"   // ViewData
	PageError  = "error"  // ErrorData
)

// HomeData is the home page: the account and the folders it may view.
type HomeData struct {
	Login   string
	Folders []FolderLink
}

// FolderLink is a folder's name and the path of its page, already escaped.
type FolderLink struct {
	Name string
	Path string
}

// FolderData is the listing of one directory in a folder. Every path in it is
// already escaped.
type FolderData struct {
	Name    string // the folder's
	Path    string // the directory's, inside the folder; empty at its top
	Up      string // the parent directory's page; empty at the top
	Search  SearchForm
	Notices []string // why the entries or their details may not be all there is
	Grid    bool     // show a grid, not rows
	Layouts []Layout
	Columns []Column
	Entries []Entry
}

// Layout is a way to show the listing, and the page that shows it that way.
type Layout struct {
	Name    string
	Path    string
	Current bool
}

// Column is a column of the listing. Path is the page sorted by it, or empty if
// it does not sort. Sorted is "ascending" or "descending" on the column that
// the page is sorted by.
type Column struct {
	Name   string
	Path   string
	Sorted string
}

// Entry is one row of the listing. Path is a folder's or a file's page, and is
// empty for anything that has none. Size, Time and TimeText are empty where Shelf does
// not know them or does not show them. Thumb is the address of its thumbnail, or
// empty. Placeholder is the class of the picture under it, or in its place.
type Entry struct {
	Name        string
	Path        string
	Kind        string
	Size        string
	Time        string // RFC 3339, for shelf.js
	TimeText    string
	Thumb       string
	Placeholder string
}

// SearchForm is the search box. Action is the search address of the directory
// it searches, already escaped, and Query is what the box holds.
type SearchForm struct {
	Action string
	Query  string
}

// SearchData is a search of one directory and everything below it. Every path
// in it is already escaped.
type SearchData struct {
	Name    string // the folder's
	Path    string // the directory's, inside the folder; empty at its top
	Browse  string // the directory's page
	Search  SearchForm
	Notices []string // why the results may not be all there is
	Results []Result
}

// Result is one row of the results. Path is a folder's or a file's own page,
// and is empty for anything that has none. Dir is the directory it is in, with the folder's
// name, and DirPath that directory's page, or empty if no address can hold it.
// Thumb and Placeholder are as in an Entry.
type Result struct {
	Name        string
	Path        string
	Kind        string
	Dir         string
	DirPath     string
	Thumb       string
	Placeholder string
}

// ViewData is the detailed view of one file. The addresses in it are already
// escaped. At most one of Picture, Video and Audio is set: the viewing link of
// the file, by what shows it. With none, Shelf cannot show the type.
type ViewData struct {
	Name    string // the file's
	Dir     string // the directory it is in, with the folder's name
	DirPath string // that directory's page
	Picture string
	Video   string
	Audio   string
}

// ErrorData is the error page. It has no place for a detail (INV-14).
type ErrorData struct {
	Status    string // the status text
	RequestID string
}

// RenderPage answers with the named page. Every HTML response comes from here,
// and nothing else sets the text/html type. The page is rendered into a buffer
// first: if RenderPage returns an error, it has sent nothing.
func RenderPage(w http.ResponseWriter, status int, name string, data any) error {
	t, ok := pages[name]
	if !ok {
		return fmt.Errorf("web: unknown page %q", name)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base.html", data); err != nil {
		return fmt.Errorf("web: render: %w", err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w) // a write error means the client went away
	return nil
}
