package web

import (
	"errors"
	"net/http"
	"path"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/media"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/viewlink"
	assets "github.com/zttimmerman/shelf/web"
)

// view is the detailed view of the file p. The page holds no file contents,
// only a new viewing link to them, and only if it can show them.
func (a *auth) view(w http.ResponseWriter, r *http.Request, p string) {
	folder := r.PathValue("folder")
	f, err := a.folders.Open(folder, p)
	switch {
	case errors.Is(err, fsroot.ErrNotFound):
		reqlog.Error(w, r, http.StatusNotFound)
		return
	case err != nil:
		a.fail(w, r, "view failed", err)
		return
	}
	_ = f.Close() // it was opened only to see that it is a file Shelf can read

	dir := path.Dir(p)
	data := assets.ViewData{
		Name:    shown(path.Base(p)),
		Dir:     shownPlace(folder, dir),
		DirPath: browsePath(folder, dir) + orderOf(r).query(),
	}
	if view := media.TypeOf(p).View; view != "" {
		link, err := a.links.Mint(current(r), folder, p)
		if err != nil {
			a.fail(w, r, "view failed", err)
			return
		}
		address := a.filesOrigin + viewlink.Prefix + link
		switch view {
		case media.Picture:
			data.Picture = address
		case media.Video:
			data.Video = address
		case media.Audio:
			data.Audio = address
		}
	}
	a.page(w, r, assets.PageView, data)
}
