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

	"github.com/zttimmerman/shelf/internal/fsroot"
	assets "github.com/zttimmerman/shelf/web"
)

// Lister reads named folders: one directory, or a search of everything below
// one. *fsroot.Roots is the real one.
type Lister interface {
	List(ctx context.Context, folder, path string, limit int) (fsroot.Listing, error)
	Search(ctx context.Context, folder, path string, limit int, match func(name string) bool) (fsroot.Found, error)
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

// order is how a listing is sorted.
type order struct {
	key    string
	desc   bool
	chosen bool // the address asks for it, so links on the page keep it
}

// orderOf reads the order from the address. A missing or unknown value is the
// default: by name, ascending.
func orderOf(r *http.Request) order {
	q := r.URL.Query()
	o := order{key: byName}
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

// query is the end of an address that keeps the order.
func (o order) query() string {
	if !o.chosen {
		return ""
	}
	dir := "asc"
	if o.desc {
		dir = "desc"
	}
	return "?sort=" + o.key + "&dir=" + dir
}

// column is the header that sorts by key: first ascending, then the other way
// round each time.
func (o order) column(name, key, page string) assets.Column {
	next := order{key: key, chosen: true}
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
func browsePath(folder, p string) string { return dirPath("/browse/", folder, p) }

// searchPath is the escaped address of a search of the same directory.
func searchPath(folder, p string) string { return dirPath("/search/", folder, p) }

func dirPath(route, folder, p string) string {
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

// folderData builds the page of the directory p from its entries.
func folderData(folder, p string, o order, entries []fsroot.Entry) assets.FolderData {
	o.sort(entries)
	page := browsePath(folder, p)
	d := assets.FolderData{Name: folder, Search: assets.SearchForm{Action: searchPath(folder, p)}, Columns: []assets.Column{
		o.column("Name", byName, page), {Name: "Type"}, o.column("Size", bySize, page), o.column("Modified", byTime, page),
	}}
	if p != "." {
		d.Path = p
		d.Up = browsePath(folder, path.Dir(p)) + o.query()
	}
	for _, e := range entries {
		x := assets.Entry{Name: shown(e.Name), Kind: string(e.Kind)}
		// A name that no valid path can hold is shown without a link.
		if e.Kind == fsroot.Dir && fsroot.ValidPath(e.Name) {
			x.Path = browsePath(folder, path.Join(p, e.Name)) + o.query()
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

// shown is a name or a query as a page shows it. html/template escapes markup,
// but passes invalid UTF-8 on.
func shown(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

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
