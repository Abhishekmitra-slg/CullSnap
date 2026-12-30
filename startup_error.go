//go:build !bindings

package main

import (
	"cullsnap/internal/logger"
	"html/template"
	"net/http"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

// startupErrorPage needs nothing from the app, because any part of it may have failed.
var startupErrorPage = template.Must(template.New("error").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>CullSnap</title><style>
body { margin: 0; padding: 32px; background: #18181b; color: #e4e4e7; font: 15px/1.5 system-ui, sans-serif; }
h1 { font-size: 20px; }
pre { padding: 12px; background: #27272a; border-radius: 6px; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; -webkit-user-select: text; }
</style></head><body>
<h1>CullSnap can't start</h1>
<pre>{{.}}</pre>
<p>Your photos are not affected. Close this window, fix the problem and start CullSnap again.</p>
</body></html>`))

// exitWithReason shows why the app cannot start and ends it once the user closes the
// window. Ending without a window would look as if nothing happened.
func exitWithReason(reason error) {
	page := func(w http.ResponseWriter, _ *http.Request) {
		if err := startupErrorPage.Execute(w, reason.Error()); err != nil && logger.Log != nil {
			logger.Log.Error("Failed to show the startup error", "error", err)
		}
	}
	err := wails.Run(&options.App{
		Title:            "CullSnap",
		Width:            640,
		Height:           400,
		AssetServer:      &assetserver.Options{Handler: http.HandlerFunc(page)},
		BackgroundColour: &options.RGBA{R: 24, G: 24, B: 27, A: 1},
	})
	if err != nil && logger.Log != nil {
		logger.Log.Error("Failed to open the window for the startup error", "error", err)
	}
	os.Exit(1)
}
