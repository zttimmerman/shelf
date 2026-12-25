// Package content is the files listener. It has no routes until viewing links
// exist, so every request gets 404. It never reads a cookie or an identity
// header (AD-2).
package content

import (
	"net/http"

	"github.com/zttimmerman/shelf/internal/authz"
)

// Routes returns the files listener's route registry.
func Routes() *authz.Registry { return authz.NewFiles(nil) }

// Handler returns the files listener's handler, or an error if the route
// audit fails.
func Handler() (http.Handler, error) { return Routes().Handler() }
