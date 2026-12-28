package authz

import (
	"slices"

	"github.com/zttimmerman/shelf/internal/config"
)

// Grants answers what a login may do (AD-3). It is fixed at startup. No other
// package decides that from the groups and rules.
type Grants struct {
	folders    []string                            // in config order
	accounts   map[string]map[string]config.Access // login to folder to access
	modifiable map[string]bool                     // folders with a modify rule
}

// NewGrants works out each listed login's access: the union of its groups'
// rules.
func NewGrants(c *config.Config) *Grants {
	g := &Grants{accounts: map[string]map[string]config.Access{}, modifiable: map[string]bool{}}
	for _, f := range c.Folders {
		g.folders = append(g.folders, f.Name)
	}
	for _, logins := range c.Groups {
		for _, l := range logins {
			g.accounts[l] = map[string]config.Access{}
		}
	}
	for _, r := range c.Rules {
		if r.Access == config.Modify {
			g.modifiable[r.Folder] = true
		}
		for _, l := range c.Groups[r.Group] {
			if g.accounts[l][r.Folder] != config.Modify { // modify includes view
				g.accounts[l][r.Folder] = r.Access
			}
		}
	}
	return g
}

// Listed reports whether a group lists the login. The match is exact,
// including case.
func (g *Grants) Listed(login string) bool {
	_, ok := g.accounts[login]
	return ok
}

// Allows reports whether the login has access to the named folder. Only View
// and Modify can be granted on a folder; any other access is refused.
func (g *Grants) Allows(login, folder string, access Access) bool {
	if !slices.Contains(g.folders, folder) {
		return false
	}
	got := g.accounts[login][folder]
	switch access {
	case View:
		return got == config.View || got == config.Modify
	case Modify:
		return got == config.Modify
	default:
		return false
	}
}

// Modifiable reports whether a rule lets any group modify the folder. It is the
// ceiling Landlock gets, not anyone's access.
func (g *Grants) Modifiable(folder string) bool { return g.modifiable[folder] }

// Exceeds reports whether some login has the access to outer but not to inner.
func (g *Grants) Exceeds(outer, inner string, access Access) bool {
	for login := range g.accounts {
		if g.Allows(login, outer, access) && !g.Allows(login, inner, access) {
			return true
		}
	}
	return false
}

// Folders returns the names of the folders the login may view, in config
// order.
func (g *Grants) Folders(login string) []string {
	var out []string
	for _, f := range g.folders {
		if g.Allows(login, f, View) {
			out = append(out, f)
		}
	}
	return out
}
