package authz

import (
	"slices"
	"testing"

	"github.com/zttimmerman/shelf/internal/config"
)

func TestGrants(t *testing.T) {
	g := NewGrants(&config.Config{
		Groups: map[string][]string{
			"admins": {"alice", "dave"},
			"family": {"bob", "dave"},
			"idle":   {"erin"},
		},
		Folders: []config.Folder{{Name: "media"}, {Name: "private"}, {Name: "photos"}, {Name: "nobody"}},
		Rules: []config.Rule{
			{Group: "family", Folder: "photos", Access: config.Modify},
			{Group: "family", Folder: "media", Access: config.View},
			{Group: "admins", Folder: "media", Access: config.Modify},
			{Group: "admins", Folder: "private", Access: config.View},
			// The weaker rule comes last and must not win.
			{Group: "admins", Folder: "media", Access: config.View},
		},
	})
	for _, f := range []string{"media", "private", "photos", "nobody", "undefined", ""} {
		if got, want := g.Modifiable(f), f == "media" || f == "photos"; got != want {
			t.Errorf("Modifiable(%q) = %v", f, got)
		}
	}
	for _, c := range []struct {
		login        string
		listed       bool
		view, modify []string
	}{
		{"alice", true, []string{"media", "private"}, []string{"media"}},
		{"bob", true, []string{"media", "photos"}, []string{"photos"}},
		{"dave", true, []string{"media", "private", "photos"}, []string{"media", "photos"}},
		{"erin", true, nil, nil},
		{"carol", false, nil, nil},
		{"Alice", false, nil, nil},
		{"alice ", false, nil, nil},
		{"admins", false, nil, nil},
		{"", false, nil, nil},
	} {
		if got := g.Listed(c.login); got != c.listed {
			t.Errorf("Listed(%q) = %v", c.login, got)
		}
		if got := g.Folders(c.login); !slices.Equal(got, c.view) {
			t.Errorf("Folders(%q) = %q, want %q", c.login, got, c.view)
		}
		for _, f := range []string{"media", "private", "photos", "nobody", "undefined", "Media", ""} {
			if got, want := g.Allows(c.login, f, View), slices.Contains(c.view, f); got != want {
				t.Errorf("Allows(%q, %q, view) = %v", c.login, f, got)
			}
			if got, want := g.Allows(c.login, f, Modify), slices.Contains(c.modify, f); got != want {
				t.Errorf("Allows(%q, %q, modify) = %v", c.login, f, got)
			}
			for _, a := range []Access{"", Public, SignedIn, ViewingLink, "admin"} {
				if g.Allows(c.login, f, a) {
					t.Errorf("Allows(%q, %q, %q) = true", c.login, f, a)
				}
			}
		}
	}
}

func TestExceeds(t *testing.T) {
	g := NewGrants(&config.Config{
		Groups:  map[string][]string{"admins": {"alice"}, "family": {"alice", "bob"}},
		Folders: []config.Folder{{Name: "media"}, {Name: "same"}, {Name: "private"}, {Name: "read"}, {Name: "nobody"}},
		Rules: []config.Rule{
			{Group: "family", Folder: "media", Access: config.Modify},
			{Group: "family", Folder: "same", Access: config.Modify},
			{Group: "admins", Folder: "private", Access: config.Modify},
			{Group: "family", Folder: "read", Access: config.View},
		},
	})
	for _, c := range []struct {
		outer, inner string
		view, modify bool
	}{
		{"media", "same", false, false},
		{"media", "private", true, true},
		{"private", "media", false, false},
		{"media", "read", false, true},
		{"read", "media", false, false},
		{"media", "nobody", true, true},
		{"nobody", "media", false, false},
	} {
		if got := g.Exceeds(c.outer, c.inner, View); got != c.view {
			t.Errorf("Exceeds(%q, %q, view) = %v", c.outer, c.inner, got)
		}
		if got := g.Exceeds(c.outer, c.inner, Modify); got != c.modify {
			t.Errorf("Exceeds(%q, %q, modify) = %v", c.outer, c.inner, got)
		}
	}
}
