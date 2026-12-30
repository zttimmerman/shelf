package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/media"
	assets "github.com/zttimmerman/shelf/web"
)

// Folders reads named folders: one directory, a search of everything below one,
// or a file. *fsroot.Roots is the real one.
type Folders interface {
	List(ctx context.Context, folder, path string, limit int) (fsroot.Listing, error)
	Search(ctx context.Context, folder, path string, limit int, match func(name string) bool) (fsroot.Found, error)
	Open(folder, path string) (*fsroot.Contents, error)
}

// The limits of one listing.
const (
	listLimit = 10_000
	listTime  = 10 * time.Second
)

// The sort keys, as in the address.
const (
	byName = "name"
	bySize = "size"
	byTime = "time"
)

// order is how a listing is sorted and laid out.
type order struct {
	key    string
	desc   bool
	chosen bool // the address asks for the sorting, so links on the page keep it
	grid   bool // as a grid, and not as rows. Every link keeps that too
}

// orderOf reads the order from the address. A missing or unknown value is the
// default: by name, ascending, as rows.
func orderOf(r *http.Request) order {
	q := r.URL.Query()
	o := order{key: byName, grid: q.Get("view") == "grid"}
	switch k := q.Get("sort"); k {
	case byName, bySize, byTime:
		o.key, o.chosen = k, true
	}
	switch q.Get("dir") {
	case "asc":
		o.chosen = true
	case "desc":
		o.desc, o.chosen = true, true
	}
	return o
}

// query is the end of an address that keeps the order and the layout.
func (o order) query() string {
	var out []string
	if o.chosen {
		dir := "asc"
		if o.desc {
			dir = "desc"
		}
		out = append(out, "sort="+o.key, "dir="+dir)
	}
	if o.grid {
		out = append(out, "view=grid")
	}
	if len(out) == 0 {
		return ""
	}
	return "?" + strings.Join(out, "&")
}

// layout is the link that shows the same page as rows or as a grid.
func (o order) layout(name string, grid bool, page string) assets.Layout {
	next := o
	next.grid = grid
	return assets.Layout{Name: name, Path: page + next.query(), Current: grid == o.grid}
}

// column is the header that sorts by key: first ascending, then the other way
// round each time.
func (o order) column(name, key, page string) assets.Column {
	next := order{key: key, chosen: true, grid: o.grid}
	c := assets.Column{Name: name}
	if o.key == key {
		next.desc = !o.desc
		c.Sorted = "ascending"
		if o.desc {
			c.Sorted = "descending"
		}
	}
	c.Path = page + next.query()
	return c
}

// sort sorts entries in place: folders first in every order, then by the key.
// An entry with no value for the key goes to the end of its group, and equal
// ones go by name. Folders have no size.
func (o order) sort(entries []fsroot.Entry) {
	// Lower case once, not in every comparison.
	type item struct {
		fsroot.Entry
		lower string
	}
	items := make([]item, len(entries))
	for i, e := range entries {
		items[i] = item{e, strings.ToLower(e.Name)}
	}
	names := func(a, b item) int {
		return cmp.Or(cmp.Compare(a.lower, b.lower), cmp.Compare(a.Name, b.Name))
	}
	// first puts the entries for which has is true before the others.
	first := func(a, b item, has func(item) bool) int {
		switch {
		case has(a) == has(b):
			return 0
		case has(a):
			return -1
		}
		return 1
	}
	dir := 1
	if o.desc {
		dir = -1
	}
	slices.SortFunc(items, func(a, b item) int {
		if c := first(a, b, func(x item) bool { return x.Kind == fsroot.Dir }); c != 0 {
			return c
		}
		switch o.key {
		case bySize:
			return cmp.Or(
				first(a, b, func(x item) bool { return x.Kind == fsroot.File }),
				dir*cmp.Compare(a.Size, b.Size),
				names(a, b))
		case byTime:
			return cmp.Or(
				first(a, b, func(x item) bool { return !x.ModTime.IsZero() }),
				dir*a.ModTime.Compare(b.ModTime),
				names(a, b))
		}
		return dir * names(a, b)
	})
	for i, x := range items {
		entries[i] = x.Entry
	}
}

// browsePath is the escaped address of a directory's page. p is a valid path in
// the folder, or "." for the folder itself.
func browsePath(folder, p string) string { return pagePath("/browse/", folder, p) }

// searchPath is the escaped address of a search of the same directory.
func searchPath(folder, p string) string { return pagePath("/search/", folder, p) }

// viewPath is the escaped address of a file's detailed view.
func viewPath(folder, p string) string { return pagePath("/view/", folder, p) }

func pagePath(route, folder, p string) string {
	// PathEscape, because html/template leaves ? and # in a path alone.
	out := route + url.PathEscape(folder)
	if p == "." {
		return out
	}
	for part := range strings.SplitSeq(p, "/") {
		out += "/" + url.PathEscape(part)
	}
	return out
}

// folderData builds the page of the directory p from its entries. It reads no
// file: thumb gives the address of a file's thumbnail, or "", from its path.
func folderData(folder, p string, o order, entries []fsroot.Entry, thumb func(p string) string) assets.FolderData {
	o.sort(entries)
	page := browsePath(folder, p)
	d := assets.FolderData{Name: shown(folder), Search: assets.SearchForm{Action: searchPath(folder, p)}, Columns: []assets.Column{
		o.column("Name", byName, page), {Name: "Type"}, o.column("Size", bySize, page), o.column("Modified", byTime, page),
	}, Grid: o.grid, Layouts: []assets.Layout{o.layout("Rows", false, page), o.layout("Grid", true, page)}}
	if p != "." {
		d.Path = shownPath(p)
		d.Up = browsePath(folder, path.Dir(p)) + o.query()
	}
	for _, e := range entries {
		x := assets.Entry{Name: shown(e.Name), Kind: string(e.Kind), Placeholder: string(e.Kind)}
		if e.Kind == fsroot.File {
			x.Placeholder = media.Placeholder(e.Name)
		}
		// A name that no valid path can hold is shown without a link.
		if self := path.Join(p, e.Name); fsroot.ValidPath(e.Name) {
			switch e.Kind {
			case fsroot.Dir:
				x.Path = browsePath(folder, self) + o.query()
			case fsroot.File:
				x.Path = viewPath(folder, self) + o.query()
				if media.TypeOf(e.Name).Thumbnail {
					x.Thumb = thumb(self)
				}
			}
		}
		if e.Kind == fsroot.File {
			x.Size = sizeText(e.Size)
		}
		if !e.ModTime.IsZero() {
			t := e.ModTime.UTC()
			x.Time, x.TimeText = t.Format(time.RFC3339), t.Format("2006-01-02 15:04 UTC")
		}
		d.Entries = append(d.Entries, x)
	}
	return d
}

// The marks in a name for some of what a reader could not see.
const (
	hiddenMark = '\uFFFD' // a control or text-direction character, or a byte that is not UTF-8
	spaceMark  = "\u2423" // a space at either end
)

// shown is a name as a page shows it, with those marks: without them,
// photo\u202Egpj.exe would look like photoexe.jpg (threat I3). Zero-width
// characters and repeated spaces inside a name are not marked, so two names can
// still look alike. html/template escapes markup, but nothing else.
func shown(name string) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return hiddenMark
		}
		return r // Map turns each bad byte into U+FFFD itself
	}, name)
	space := func(r rune) bool { return unicode.Is(unicode.Zs, r) }
	rest := strings.TrimLeftFunc(s, space)
	inner := strings.TrimRightFunc(rest, space)
	marks := func(spaces string) string { return strings.Repeat(spaceMark, utf8.RuneCountInString(spaces)) }
	return marks(s[:len(s)-len(rest)]) + inner + marks(rest[len(inner):])
}

// shownPath is a path as a page shows it, with each name in it marked.
func shownPath(p string) string {
	parts := strings.Split(p, "/")
	for i, name := range parts {
		parts[i] = shown(name)
	}
	return strings.Join(parts, "/")
}

// shownPlace is a directory in a folder, or the folder itself, as a page shows
// it.
func shownPlace(folder, dir string) string {
	if dir == "." {
		return shown(folder)
	}
	return shown(folder) + "/" + shownPath(dir)
}

// sizeText is a size in decimal units, as disk makers count: 1 kB is 1000 B.
func sizeText(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10) + " B"
	}
	f, unit := float64(n)/1000, 0
	for ; f >= 999.95 && unit < 5; unit++ { // 999.95 rounds up to 1000.0
		f /= 1000
	}
	return strconv.FormatFloat(f, 'f', 1, 64) + " " + "kMGTPE"[unit:unit+1] + "B"
}
