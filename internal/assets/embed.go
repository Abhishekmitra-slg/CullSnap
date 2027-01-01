// Package assets holds the files that are built into the app.
package assets

import _ "embed"

// IconBytes is the icon of the window on Linux, written by tools/logo.
//
//go:embed icon.png
var IconBytes []byte
