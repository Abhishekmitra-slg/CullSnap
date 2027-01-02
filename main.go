package main

import (
	"context"
	"cullsnap/internal/agent/bridge"
	"cullsnap/internal/agent/lock"
	"cullsnap/internal/app"
	"cullsnap/internal/applock"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/logger"
	"cullsnap/internal/macmenu"
	"cullsnap/internal/media"
	"cullsnap/internal/paths"
	"cullsnap/internal/raw"
	"cullsnap/internal/storage"
	"cullsnap/internal/video"
	"embed"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	icons "cullsnap/internal/assets"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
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
	// First of all: an agent starts CullSnap as its way to CullSnap's tools, and
	// that process must not open a window, the data folders or the log.
	if code, ran := bridge.Main(os.Args); ran {
		os.Exit(code)
	}

	// On Linux CullSnap locks itself in and then becomes an agent's program.
	if code, ran := lock.Main(os.Args); ran {
		os.Exit(code)
	}

	// Also before the app's own: a program of the person's starts this one.
	if code, ran := pipe.Main(os.Args, version); ran {
		os.Exit(code)
	}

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

	// `cullsnap open` must never start a second CullSnap: moves and exports are
	// kept apart inside one process only. The system lets go when we end.
	running, err := applock.Hold(filepath.Join(layout.Config, applock.Name))
	if err != nil {
		logger.Log.Warn("Failed to mark CullSnap as running", "error", err)
	} else {
		defer running() //nolint:errcheck // best-effort cleanup on exit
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
	application.LargePicture = mediaServer.LargePicture
	application.PathAllowed = mediaServer.Allowed
	application.FolderAllowed = mediaServer.AllowedFolder
	application.FullPicture = mediaServer.FullPicture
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

	// So that the window does not open dark for someone with the light theme.
	red, green, blue := app.WindowBackground(store)

	// Create application with options
	var appCtx context.Context

	err = wails.Run(&options.App{
		Menu:             buildAppMenu(func() context.Context { return appCtx }),
		Title:            "CullSnap",
		Width:            1200,
		Height:           800,
		MinWidth:         1100,
		MinHeight:        700,
		WindowStartState: options.Maximised,
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: pagePolicy(mediaURL),
		},
		BackgroundColour: &options.RGBA{R: red, G: green, B: blue, A: 1},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true,
			// Stops the web view from opening a dropped photo in place of the app. Not
			// on Windows: there the page reads the dropped paths itself, and this
			// option keeps drops from reaching it at all.
			DisableWebViewDrop: runtime.GOOS != "windows",
		},
		OnStartup: func(ctx context.Context) {
			appCtx = ctx
			application.Startup(ctx)
		},
		// The menu exists by now, which macmenu needs.
		OnDomReady: func(ctx context.Context) {
			macmenu.Route(func(event string) { wailsRuntime.EventsEmit(ctx, event) })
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
			// Without it, Tab skips buttons and checkboxes unless the person has
			// turned on keyboard navigation in the system settings.
			Preferences: &mac.Preferences{TabFocusesLinks: mac.Enabled},
			// The blurred desktop behind a translucent window tints the greys,
			// and macOS draws it all the time.
			WindowIsTranslucent: false,
		},
		Linux: &linux.Options{
			Icon: icons.IconBytes,
			// What Wails uses without these options. Left out here, it would turn
			// on hardware acceleration, which breaks the page on some computers.
			WebviewGpuPolicy: linux.WebviewGpuPolicyNever,
		},
	})
	if err != nil {
		logger.Log.Error("Error starting Wails", "error", err)
	}
}

// buildAppMenu creates the macOS/Windows application menu bar. The entries that act on
// the page send it an event, and own their Cmd/Ctrl keys: the page must not act on those
// as well. Single letters are no accelerators here, because they would act while text is
// typed, so the page keeps them. appContext returns nil until the window is there.
func buildAppMenu(appContext func() context.Context) *menu.Menu {
	withContext := func(act func(ctx context.Context)) menu.Callback {
		return func(_ *menu.CallbackData) {
			if ctx := appContext(); ctx != nil {
				act(ctx)
			}
		}
	}
	send := func(event string) menu.Callback {
		return withContext(func(ctx context.Context) { wailsRuntime.EventsEmit(ctx, event) })
	}

	appMenu := menu.NewMenu()

	// App menu (macOS only — auto-mapped by Wails)
	appMenu.Append(menu.AppMenu())

	fileMenu := appMenu.AddSubmenu("File")
	fileMenu.AddText("Open Folder...", keys.CmdOrCtrl("o"), send("menu:open-folder"))
	fileMenu.AddSeparator()
	// The app has one window, so closing it ends the app, as its close button does.
	fileMenu.AddText("Close Window", keys.CmdOrCtrl("w"), withContext(wailsRuntime.Quit))

	viewMenu := appMenu.AddSubmenu("View")
	viewMenu.AddText("Settings", keys.CmdOrCtrl(","), send("menu:settings"))
	viewMenu.AddSeparator()
	viewMenu.AddText("Grid (G)", nil, send("menu:grid"))
	viewMenu.AddText("Cull (E)", nil, send("menu:cull"))
	viewMenu.AddSeparator()
	viewMenu.AddText("Sidebar", keys.CmdOrCtrl("b"), send("menu:sidebar"))
	viewMenu.AddText("Inspector", keys.CmdOrCtrl("i"), send("menu:ai-panel"))
	viewMenu.AddText("Hide Panels (H)", nil, send("menu:panels"))

	// Edit menu
	appMenu.Append(menu.EditMenu())

	windowMenu := appMenu.AddSubmenu("Window")
	windowMenu.AddText("Minimize", keys.CmdOrCtrl("m"), withContext(wailsRuntime.WindowMinimise))
	windowMenu.AddText("Zoom", nil, withContext(wailsRuntime.WindowToggleMaximise))

	helpMenu := appMenu.AddSubmenu("Help")
	helpMenu.AddText("CullSnap Guide", keys.CmdOrCtrl("/"), send("menu:help"))
	helpMenu.AddText("About CullSnap", nil, send("menu:about"))
	helpMenu.AddText("Open Logs", nil, send("menu:logs"))

	return appMenu
}
