package main

import (
	"context"
	"cullsnap/internal/app"
	"cullsnap/internal/logger"
	"cullsnap/internal/media"
	"cullsnap/internal/paths"
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"cullsnap/internal/video"
	"embed"
	"fmt"
	"mime"
	"os"
	"strconv"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed CONTRIBUTORS.yml
var contributorsYML string

//go:embed keys/update_signing.pub
var updatePublicKey []byte

//go:embed CHANGELOG.md
var changelogMD string

// version and Google Drive OAuth credentials are set at build time via ldflags:
//
//	-X main.version=vX.Y.Z
//	-X main.googleDriveClientID=<id>
//	-X main.googleDriveClientSecret=<secret>
//
// For local development, set GOOGLE_DRIVE_CLIENT_ID and GOOGLE_DRIVE_CLIENT_SECRET env vars.
var (
	version                 = "dev"
	googleDriveClientID     = "" // injected via ldflags in CI
	googleDriveClientSecret = "" // injected via ldflags in CI
)

func main() {
	// Register video MIME types explicitly.
	// mime.AddExtensionType overrides whatever the OS registry/database has,
	// ensuring correct Content-Type on all platforms (Windows registry is missing
	// mkv/webm; macOS may not have all).
	_ = mime.AddExtensionType(".mov", "video/quicktime")
	_ = mime.AddExtensionType(".mkv", "video/x-matroska")
	_ = mime.AddExtensionType(".webm", "video/webm")
	_ = mime.AddExtensionType(".mp4", "video/mp4")
	_ = mime.AddExtensionType(".avi", "video/x-msvideo")

	// Determine App Data Directory
	layout, err := paths.Resolve()
	if err != nil {
		exitWithReason(fmt.Errorf("CullSnap could not find the folder for its data: %w", err))
	}
	appDir := layout.Config
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		exitWithReason(fmt.Errorf("CullSnap could not create the folder for its data: %w", err))
	}

	// Init Logger
	if err := logger.Init(layout.Log()); err != nil {
		exitWithReason(fmt.Errorf("CullSnap could not create its log file: %w", err))
	}
	logger.Log.Info("Application starting", "dir", appDir)
	logger.Log.Debug("Data folders", "config", layout.Config, "cache", layout.Cache,
		"runtime", layout.Runtime, "pictures", layout.Pictures)
	if dir := os.Getenv(paths.DataDirEnv); dir != "" {
		logger.Log.Info("Data folders redirected", "variable", paths.DataDirEnv, "dir", dir)
	}

	// Startup downloads missing tools once the window is open.
	if err := video.Init(layout.Runtime); err != nil {
		logger.Log.Info("FFmpeg is not installed yet", "reason", err)
	}

	// Init RAW preview cache
	if err := raw.InitPreviewCache(layout.Previews()); err != nil {
		logger.Log.Warn("Failed to initialize preview cache", "error", err)
	}

	// Init Storage
	store, err := storage.NewSQLiteStore(layout.Database())
	if err != nil {
		logger.Log.Error("CRITICAL: Failed to init storage", "error", err)
		exitWithReason(fmt.Errorf("CullSnap could not open its database: %w", err))
	}
	defer store.Close() //nolint:errcheck // best-effort cleanup on exit

	// serverCtx is cancelled in OnShutdown so semaphore-blocked goroutines exit cleanly.
	serverCtx, serverCancel := context.WithCancel(context.Background())

	// Read MaxConnections from persisted config; fall back to 20 if not set.
	maxConn := 20
	if val, _ := store.GetConfig("maxConnections"); val != "" {
		if n, err := strconv.Atoi(val); err == nil && n >= 10 && n <= 50 {
			maxConn = n
		}
	}

	// Read cacheDir from persisted config; fall back to OS default.
	cacheDir := ""
	if val, _ := store.GetConfig("cacheDir"); val != "" {
		cacheDir = val
	}
	if cacheDir == "" {
		cacheDir = layout.Thumbs()
	}

	// Read useNativeSips from persisted config; fall back to platform default (true on macOS).
	useNativeSips := true
	if val, _ := store.GetConfig("useNativeSips"); val == "false" {
		useNativeSips = false
	}

	mediaServer := media.NewServer(serverCtx, cacheDir, maxConn, useNativeSips)
	mediaURL, err := mediaServer.Start()
	if err != nil {
		logger.Log.Error("Failed to start media server, photos cannot be shown", "error", err)
	}

	// Create an instance of the app structure
	application := app.NewApp(store)
	app.HoldUntilStarted(application)
	application.Paths = layout
	application.OnAllowDir = mediaServer.AllowDirectory
	application.MediaURL = mediaURL
	application.Version = version
	application.ContributorsRaw = contributorsYML
	application.ChangelogRaw = changelogMD
	application.UpdatePublicKey = updatePublicKey

	// Google Drive OAuth credentials: ldflags (CI) → env vars (local dev)
	gdID := googleDriveClientID
	gdSecret := googleDriveClientSecret
	if gdID == "" {
		gdID = os.Getenv("GOOGLE_DRIVE_CLIENT_ID")
	}
	if gdSecret == "" {
		gdSecret = os.Getenv("GOOGLE_DRIVE_CLIENT_SECRET")
	}
	application.GoogleDriveClientID = gdID
	application.GoogleDriveClientSecret = gdSecret

	// Build application menu (macOS menu bar / Windows menu)
	appMenu := buildAppMenu()

	// So that the window does not open dark for someone with the light theme.
	red, green, blue := app.WindowBackground(store)

	// Create application with options
	var appCtx context.Context

	// Wire menu item callbacks to emit events after context is available.
	appMenu.Items[1].SubMenu.Items[0].Click = func(_ *menu.CallbackData) { wailsRuntime.EventsEmit(appCtx, "menu:open-folder") }
	appMenu.Items[2].SubMenu.Items[0].Click = func(_ *menu.CallbackData) { wailsRuntime.EventsEmit(appCtx, "menu:settings") }
	appMenu.Items[2].SubMenu.Items[2].Click = func(_ *menu.CallbackData) { wailsRuntime.EventsEmit(appCtx, "menu:ai-panel") }

	err = wails.Run(&options.App{
		Menu:             appMenu,
		Title:            "CullSnap",
		Width:            1200,
		Height:           800,
		MinWidth:         1100,
		MinHeight:        700,
		WindowStartState: options.Maximised,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: red, G: green, B: blue, A: 1},
		OnStartup: func(ctx context.Context) {
			appCtx = ctx
			application.Startup(ctx)
		},
		OnShutdown: func(ctx context.Context) {
			serverCancel()
			application.Shutdown()
		},
		Bind: []interface{}{
			application,
		},
		Mac: &mac.Options{
			TitleBar: &mac.TitleBar{
				TitlebarAppearsTransparent: true,
				HideTitle:                  true,
				HideTitleBar:               false,
				FullSizeContent:            false,
				UseToolbar:                 true, // 52 px, so the window buttons sit centred in the toolbar
				HideToolbarSeparator:       true,
			},
			WebviewIsTransparent: true,
			// The blurred desktop behind a translucent window tints the greys,
			// and macOS draws it all the time.
			WindowIsTranslucent: false,
		},
	})
	if err != nil {
		logger.Log.Error("Error starting Wails", "error", err)
	}
}

// buildAppMenu creates the macOS/Windows application menu bar.
// Menu item Click callbacks are wired after construction (they need appCtx).
func buildAppMenu() *menu.Menu {
	appMenu := menu.NewMenu()

	// App menu (macOS only — auto-mapped by Wails)
	appMenu.Append(menu.AppMenu())

	// File menu
	fileMenu := appMenu.AddSubmenu("File")
	fileMenu.AddText("Open Folder...", keys.CmdOrCtrl("o"), nil) // [0] — wired later
	fileMenu.AddSeparator()                                      // [1]
	fileMenu.AddText("Close Window", keys.CmdOrCtrl("w"), func(_ *menu.CallbackData) {})

	// View menu
	viewMenu := appMenu.AddSubmenu("View")
	viewMenu.AddText("Settings", keys.CmdOrCtrl(","), nil)        // [0] — wired later
	viewMenu.AddSeparator()                                       // [1]
	viewMenu.AddText("Toggle AI Panel", keys.CmdOrCtrl("i"), nil) // [2] — wired later

	// Edit menu
	appMenu.Append(menu.EditMenu())

	// Window menu
	windowMenu := appMenu.AddSubmenu("Window")
	windowMenu.AddText("Minimize", keys.CmdOrCtrl("m"), func(_ *menu.CallbackData) {})
	windowMenu.AddText("Zoom", nil, func(_ *menu.CallbackData) {})

	// Help menu
	helpMenu := appMenu.AddSubmenu("Help")
	helpMenu.AddText("CullSnap Help", nil, nil)

	return appMenu
}
