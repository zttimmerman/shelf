package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/media"
	"github.com/zttimmerman/shelf/internal/reqlog"
	assets "github.com/zttimmerman/shelf/web"
)

// The limits of one search (E01-REQ-43, threat D2).
const (
	searchLimit = 500
	searchTime  = 10 * time.Second
)

// search looks for the query in the names in a directory and everything below
// it. With no query it only shows the search box.
func (a *auth) search(w http.ResponseWriter, r *http.Request, p string) {
	folder := r.PathValue("folder")
	query := strings.TrimSpace(r.URL.Query().Get("q")) // phone keyboards add spaces
	if query == "" {
		a.page(w, r, assets.PageSearch, searchData(folder, p, "", nil, nil))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), searchTime)
	defer cancel()
	folded := foldCase(query)
	found, err := a.folders.Search(ctx, folder, p, searchLimit, func(name string) bool {
		return strings.Contains(foldCase(name), folded)
	})
	timedOut := errors.Is(err, context.DeadlineExceeded)
	switch {
	case errors.Is(err, context.Canceled): // by the request's own context: the client left
		a.log.Info("search canceled", "request_id", reqlog.ID(r.Context()))
		// Nobody reads this answer. It keeps the request's log line from
		// reporting a finished search.
		reqlog.Error(w, r, http.StatusServiceUnavailable)
		return
	case errors.Is(err, fsroot.ErrNotFound):
		reqlog.Error(w, r, http.StatusNotFound)
		return
	case err != nil && !timedOut:
		a.fail(w, r, "search failed", err)
		return
	}

	data := searchData(folder, p, query, found.Matches, a.thumb(r, folder))
	if found.Limited {
		data.Notices = append(data.Notices, fmt.Sprintf("Partial results: the search stopped at %d results.", searchLimit))
	}
	if timedOut {
		data.Notices = append(data.Notices, fmt.Sprintf("Partial results: the search stopped after %.0f seconds.", searchTime.Seconds()))
	}
	if found.Unreadable > 0 {
		a.log.Warn("search could not read some folders or links", "request_id", reqlog.ID(r.Context()),
			"count", found.Unreadable, "error", found.Cause.Error())
		data.Notices = append(data.Notices, "Some folders or links could not be read, so results may be missing.")
	}
	a.page(w, r, assets.PageSearch, data)
}

// foldCase gives strings that differ only in case the same form. Lower case is
// not enough: σ and ς are both lower case for Σ.
func foldCase(s string) string { return strings.Map(foldRune, s) }

// foldRune is the smallest of the runes that differ from r only in case.
func foldRune(r rune) rune {
	if r <= unicode.MaxASCII {
		if 'a' <= r && r <= 'z' {
			r -= 'a' - 'A'
		}
		return r
	}
	r = unicode.ToLower(r) // İ is i in lower case, but SimpleFold does not say so
	least := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		least = min(least, f)
	}
	return least
}

// searchData builds the page of a search of the directory p. It sorts the
// matches in place: by location, each directory before what is below it, then
// by name. It reads no file: thumb is as for folderData.
func searchData(folder, p, query string, matches []fsroot.Match, thumb func(p string) string) assets.SearchData {
	d := assets.SearchData{
		Name:   shown(folder),
		Browse: browsePath(folder, p),
		// The query is as typed, but valid UTF-8. It is not marked: the box sends
		// it again, and a mark would then be searched for.
		Search: assets.SearchForm{Action: searchPath(folder, p), Query: strings.ToValidUTF8(query, "\uFFFD")},
	}
	if p != "." {
		d.Path = shownPath(p)
	}
	// place is a directory as a sort key. The top is first. NUL is in no name
	// and sorts before all that is, so what is below a/b comes before a/b c.
	place := func(dir string) string {
		if dir == "." {
			return ""
		}
		return strings.ReplaceAll(dir, "/", "\x00")
	}
	slices.SortFunc(matches, func(a, b fsroot.Match) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(place(a.Dir)), strings.ToLower(place(b.Dir))), cmp.Compare(place(a.Dir), place(b.Dir)),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	for _, m := range matches {
		x := assets.Result{Name: shown(m.Name), Kind: string(m.Kind), Dir: shownPlace(folder, m.Dir), Placeholder: string(m.Kind)}
		if m.Kind == fsroot.File {
			x.Placeholder = media.Placeholder(m.Name)
		}
		// A path that no address can hold is shown without a link.
		if fsroot.ValidPath(m.Dir) {
			x.DirPath = browsePath(folder, m.Dir)
			if self := path.Join(m.Dir, m.Name); fsroot.ValidPath(self) {
				switch m.Kind {
				case fsroot.Dir:
					x.Path = browsePath(folder, self)
				case fsroot.File:
					x.Path = viewPath(folder, self)
					if media.TypeOf(m.Name).Thumbnail {
						x.Thumb = thumb(self)
					}
				}
			}
		}
		d.Results = append(d.Results, x)
	}
	return d
}
