# The running app

## Wails

- `main.go` puts the parts together. The window calls exported methods of `App` through `frontend/wailsjs`, which is generated and committed, because CI runs `tsc` before it builds the app.
- Every exported method can be called at any time, also before `Startup` is over. Methods that take time begin with `ctx, end, err := a.begin("…")` and `defer end(&err)`. After a panic Wails never answers the call, and `end` turns the panic into an error.
- `window.confirm`, `alert` and `prompt` don't work in the web view. Use a dialog of `src/ui`.
- `EventsOff` of Wails removes the listeners of every component. Use `useBackendEvent`.
- Dropped files arrive through `OnFileDrop` of Wails, not through HTML events (`src/welcome/useFolderDrop.ts`). `DisableWebViewDrop` stays off on Windows, where it keeps drops from arriving.
- Keys with Cmd or Ctrl that a menu entry has belong to the menu of the app (`buildAppMenu` in `main.go`), which sends the page a `menu:*` event. Don't listen for them in the page too.
- Dialogs set `aria-modal="true"`. Otherwise the keys for culling stay active behind them (`frontend/src/shortcuts.ts`). A view that covers the photos sets `data-takes-keys`.
- On Linux the content security policy works only with WebKitGTK 4.1, which `scripts/wails.sh` picks when it is installed.

## Started as a bridge

An agent starts CullSnap itself with `--agent-bridge` to reach its tools. `main()` checks for that first, before it opens any folder, log or database, and `internal/agent/bridge` does the rest. It imports only the standard library and `internal/reread`.

Every running app holds a shared lock (`internal/applock`), which `cullsnap open` looks at so that it never starts a second one.

A program of the person's own comes in the same way through `cullsnap mcp`, which `main()` also checks for early and `internal/connect/pipe` runs. So do the commands, when the program is started with arguments through a link named `cullsnap`. A Windows terminal neither waits for the app nor shows its output, so there `cullsnap` is a console program of its own (`tools/cullsnap-pipe`), which `scripts/wails.sh` builds before a Windows build and the app carries.

Both ends of these sockets read through `internal/reread` after the greeting, because Windows can miss that the other side closed.

## Work and shutdown

- In `internal/app`: `a.runInBackground` instead of `go`, `a.emit` instead of `EventsEmit`, and `a.config()` to read settings. That is a snapshot, which must not be changed. They are wrappers of `internal/work`.
- Long work is a job: `job := a.jobs.Start(…)`, then `defer job.Finish(ctx, &err)`, so that it shows in the window's list and always ends.
- `Shutdown` closes the description engine (`engine.Close`) before it waits for other work, which may be waiting for the engine, and waits for all work before the database closes. Wails never cancels its own context.

## Database

- SQLite through `internal/storage`: settings, marks, scores, moves and the record.
- Every method that writes takes `s.mu.Lock()`.
- The layout changes only with a new step at the end of `upgradeSteps` in `internal/storage/upgrade_steps.go`. The skill `cullsnap-change-database` has the details.

## Folders

- Downloaded programs and models are in `~/.cullsnap`, with one folder for each build of llama.cpp. `internal/paths` knows all places, and `CULLSNAP_DATA_DIR` moves them.
- Interface errors reach `cullsnap.log` through `reportError` in `frontend/src/errorLog.ts`.

## Systems

- Code for one system is chosen by build tags, mainly in `internal/device` and `internal/heic`.
- The version is built in with `-X main.version`.
- On macOS, `internal/macmenu` points Undo and Redo of the Edit menu at the page (`menu:undo`, `menu:redo`).

## Release

A pushed tag `v…` builds, signs and publishes everything by `release.yml`, the Homebrew cask included. Started by hand in the Actions tab, the same workflow is a rehearsal that publishes nothing.
