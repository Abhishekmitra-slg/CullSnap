//go:build dev

package main

import "github.com/wailsapp/wails/v2/pkg/options/assetserver"

// pagePolicy adds no content security policy under "wails dev": the development
// server reloads the page with inline script and a web socket, which the policy of
// the built app forbids.
func pagePolicy(string) assetserver.Middleware { return nil }
