// Package config loads Shelf's configuration file.
//
// Story 5 adds the strict decoder (toml.NewDecoder, DisallowUnknownFields,
// Decode). Until then this blank import keeps the go-toml pin from the TOML
// parser ADR in go.mod, so `go mod tidy` does not drop it.
package config

import _ "github.com/pelletier/go-toml/v2" // pinned by the TOML parser ADR; story 5 uses it
