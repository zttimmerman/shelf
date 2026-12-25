package web

import (
	"net/http"
	"net/url"

	assets "github.com/zttimmerman/shelf/web"
)

// home lists the folders the account may view.
func (a *auth) home(w http.ResponseWriter, r *http.Request) {
	login := current(r).Login
	data := assets.HomeData{Login: login}
	for _, f := range a.grants.Folders(login) {
		// PathEscape, because html/template leaves ? and # in a path alone.
		data.Folders = append(data.Folders, assets.FolderLink{Name: f, Path: "/browse/" + url.PathEscape(f)})
	}
	a.page(w, r, assets.PageHome, data)
}

// folder shows a folder's page. The authorizer has checked that the account
// may view it. Story 1.8 adds the listing.
func (a *auth) folder(w http.ResponseWriter, r *http.Request) {
	a.page(w, r, assets.PageFolder, assets.FolderData{Name: r.PathValue("folder")})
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
