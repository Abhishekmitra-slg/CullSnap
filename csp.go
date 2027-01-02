//go:build !dev

package main

import (
	"cullsnap/internal/media"

	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

func pagePolicy(mediaURL string) assetserver.Middleware {
	return media.PolicyMiddleware(mediaURL)
}
