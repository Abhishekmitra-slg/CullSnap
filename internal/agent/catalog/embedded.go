package catalog

import _ "embed"

// catalog.json is written by tools/agentcatalog and reviewed as a whole.
//
//go:embed catalog.json
var embedded []byte

// Default returns the catalog built into the app.
func Default() (*Catalog, error) { return Parse(embedded) }
