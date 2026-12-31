//go:build !dev

package main

import (
	"cullsnap/internal/media"

	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

// pagePolicy returns what puts the content security policy on the app's page.
func pagePolicy(mediaURL string) assetserver.Middleware {
	return media.PolicyMiddleware(mediaURL)
}
