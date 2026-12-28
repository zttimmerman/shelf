package web

import (
	"errors"
	"net/http"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	assets "github.com/zttimmerman/shelf/web"
)

// home lists the folders the account may view.
func (a *auth) home(w http.ResponseWriter, r *http.Request) {
	login := current(r).Login
	data := assets.HomeData{Login: login}
	for _, f := range a.grants.Folders(login) {
		data.Folders = append(data.Folders, assets.FolderLink{Name: f, Path: browsePath(f, ".")})
	}
	a.page(w, r, assets.PageHome, data)
}

// dirPage answers with a page about the directory p of the request's {folder}.
// The authorizer has checked that the account may view the folder.
type dirPage func(w http.ResponseWriter, r *http.Request, p string)

// top serves a page about the folder's top directory.
func top(page dirPage) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { page(w, r, ".") })
}

// below serves a page about the directory in {path}. A path is refused as it
// came if it breaks a rule (INV-04); "" and "." would be the top again. The
// rules apply after HTTP's one decode, so 2024%2Ftrip is 2024/trip.
func below(page dirPage) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.PathValue("path")
		if p == "." || !fsroot.ValidPath(p) {
			reqlog.Error(w, r, http.StatusNotFound)
			return
		}
		page(w, r, p)
	})
}

// list lists a directory.
func (a *auth) list(w http.ResponseWriter, r *http.Request, p string) {
	folder := r.PathValue("folder")
	entries, err := a.folders.List(folder, p)
	switch {
	case errors.Is(err, fsroot.ErrNotFound):
		reqlog.Error(w, r, http.StatusNotFound)
	case err != nil:
		a.fail(w, r, "listing failed", err)
	default:
		a.page(w, r, assets.PageFolder, folderData(folder, p, orderOf(r), entries))
	}
}

func (a *auth) page(w http.ResponseWriter, r *http.Request, name string, data any) {
	if err := assets.RenderPage(w, http.StatusOK, name, data); err != nil {
		a.fail(w, r, "page failed", err)
	}
}

// ErrorPage is the app listener's reqlog.ErrorPage.
func ErrorPage(w http.ResponseWriter, status int, requestID string) error {
	return assets.RenderPage(w, status, assets.PageError, assets.ErrorData{Status: http.StatusText(status), RequestID: requestID})
}
