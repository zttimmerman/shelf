package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/viewlink"
	assets "github.com/zttimmerman/shelf/web"
)

// home lists the folders the account may view.
func (a *auth) home(w http.ResponseWriter, r *http.Request) {
	login := current(r).Login
	data := assets.HomeData{Login: login}
	for _, f := range a.grants.Folders(login) {
		data.Folders = append(data.Folders, assets.FolderLink{Name: shown(f), Path: browsePath(f, ".")})
	}
	a.page(w, r, assets.PageHome, data)
}

// pathPage answers with a page about the directory or file p of the request's
// {folder}. The authorizer has checked that the account may view the folder.
type pathPage func(w http.ResponseWriter, r *http.Request, p string)

// top serves a page about the folder's top directory.
func top(page pathPage) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { page(w, r, ".") })
}

// below serves a page about the directory or file in {path}. A path is refused as it
// came if it breaks a rule (INV-04); "" and "." would be the top again. The
// rules apply after HTTP's one decode, so 2024%2Ftrip is 2024/trip.
func below(page pathPage) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.PathValue("path")
		if p == "." || !fsroot.ValidPath(p) {
			reqlog.Error(w, r, http.StatusNotFound)
			return
		}
		page(w, r, p)
	})
}

// list lists a directory. Past a limit it shows what was read.
func (a *auth) list(w http.ResponseWriter, r *http.Request, p string) {
	folder := r.PathValue("folder")
	ctx, cancel := context.WithTimeout(r.Context(), listTime)
	defer cancel()
	listing, err := a.folders.List(ctx, folder, p, listLimit)
	timedOut := errors.Is(err, context.DeadlineExceeded)
	switch {
	case errors.Is(err, context.Canceled): // by the request's own context: the client left
		a.log.Info("listing canceled", "request_id", reqlog.ID(r.Context()))
		// As for a search: nobody reads this answer.
		reqlog.Error(w, r, http.StatusServiceUnavailable)
		return
	case errors.Is(err, fsroot.ErrNotFound):
		reqlog.Error(w, r, http.StatusNotFound)
		return
	case err != nil && !timedOut:
		a.fail(w, r, "listing failed", err)
		return
	}

	data := folderData(folder, p, orderOf(r), listing.Entries, a.thumb(r, folder))
	// What was read came in the disk's order, so what is missing is not simply
	// the end of the sorted list. After a timeout, nothing may be missing.
	if listing.Limited {
		data.Notices = append(data.Notices, fmt.Sprintf("Partial listing: Shelf stopped at %d entries. The missing entries can belong anywhere in the list.", listLimit))
	}
	if timedOut {
		data.Notices = append(data.Notices, fmt.Sprintf("Shelf stopped reading after %.0f seconds, so entries may be missing from anywhere in the list.", listTime.Seconds()))
	}
	if listing.Unreadable > 0 {
		a.log.Warn("listing could not read some entries", "request_id", reqlog.ID(r.Context()),
			"count", listing.Unreadable, "error", listing.Cause.Error())
		data.Notices = append(data.Notices, "Some entries could not be read, so their details are missing.")
	}
	a.page(w, r, assets.PageFolder, data)
}

// thumb returns what gives the address of the thumbnail of a file in the folder,
// from its path, for the session of the request. The address is empty if the path
// does not fit in a link.
func (a *auth) thumb(r *http.Request, folder string) func(p string) string {
	return func(p string) string {
		link, err := a.links.Mint(current(r), folder, p)
		if err != nil {
			return ""
		}
		return a.filesOrigin + viewlink.Prefix + link + viewlink.Thumb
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
