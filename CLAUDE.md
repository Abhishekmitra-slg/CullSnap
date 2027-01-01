# CullSnap

Desktop photo/video culling tool. Wails v2 (Go backend) + React/Vite frontend.

## Commands

```bash
# Development
make dev                     # Run app with hot reload (frontend + backend)
cd frontend && npm run dev   # Frontend only

# Wails CLI: always through scripts/wails.sh, which takes its version from go.mod
bash scripts/wails.sh generate module   # Regenerate frontend/wailsjs (CI fails if stale)

# Build
make build                   # Lint + build (VERSION=vX.Y.Z for release)
make test                    # Go tests: go test ./internal/...
make generate                # After changing internal/actions: tools.json, the commands and docs/automation.md (CI fails if stale)
CULLSNAP_TEST_MODELS=1 go test -v -run TestRealModels ./internal/app  # Whole analyses with the real AI models (270 MB download)
make lint                    # go fmt + go vet
CULLSNAP_DATA_DIR=/abs/dir   # Keep all app data below this folder, so tests and builds never touch real data. Not redirected: sign-in tokens (keychain) and the system's temp folder

# Frontend
cd frontend && npm ci        # Install deps
cd frontend && npx tsc --noEmit  # Type check
cd frontend && npm test          # Vitest + React Testing Library
cd frontend && npm run lint      # ESLint, including the React hooks and accessibility rules
cd frontend && npm run guide:check     # Is every feature in the guide? Part of `npm run build`, so CI and releases stop on a gap
cd frontend && npm run guide:reviewed  # After reading the pages that guide:check names: record that they still fit

# Interface tests (Docker): pictures, accessibility, idle, and the WebKit of macOS 12
scripts/interface-tests.sh            # CI job "Interface"
scripts/interface-tests.sh --update   # after a visible change: renew frontend/screenshots and look at them

# Formatting — ALWAYS use golangci-lint, never standalone gofumpt
golangci-lint fmt ./internal/...

# Release — fully automated. To rehearse without publishing: run the "Wails Build" workflow by hand (Actions tab)
git tag vX.Y.Z && git push origin vX.Y.Z
```

## Architecture

```
main.go              — Entry point, wires the parts together
internal/
  app/               — Core Wails-bound methods (app.go, ai_methods.go, cloud.go, device.go)
  work/              — What may run and when: `Host` refuses work while closing, waits for startup, turns panics into errors and sends the events. `App` and the backend's services share it
  photofiles/        — The locks on the files of shots, and the one-scan-or-move-at-a-time lock
  shoot/             — The photos of a folder as the window shows them (`Index`, RAW and JPEG as one photo, marks merged), for callers without a window. The rules are those of `frontend/src/shots.ts`: add a case to `testdata/pairs.json`, which both test
  analysis/          — What is known of analyzed photos: scores, faces, people, their pictures and rankings. `App` keeps the bound methods; running an analysis is still in `app` (S3-7). No provider, key or money
  exporting/         — The export sheet's backend: where to, how much, and the export as a job. `App` keeps the bound methods; it owns no state
  moves/             — Moving rejects and duplicates aside, undoing it, and the search for similar shots with its groups. `App` keeps the bound methods; it knows no AI (the search gets `KeeperScores` handed in)
  ratings/           — Keeps star ratings and `.xmp` files agreeing (its worker and its questions); `App`'s rating methods only call it
  actions/           — The one list of what callers (agents, the person's own programs) can do. **Every exported method of `App` needs an entry in `list.go`** (open or `Closed`), or a test fails. `List.Invoke` is the only way a handler runs; setting keys also go into `AskableSettings`. Tools read the app only through `actions.Library` (`internal/app/agent_library.go`) and put things before the person only through `actions.Desk`, which a caller's `Scope` implements; they answer with ids, never with a file's name or path, and every field of an answer has a `sees` tag naming its line of the setup sheet
  actiongen/         — Writes what follows from `actions` (run by `tools/actiongen`) and compares the tools with an older version
  connect/command/   — What a command is, apart so that the generator builds without its own output
  connect/           — Connections of the person's own programs (`app/connect.go`; off unless `CULLSNAP_CONNECT=1`, MCP only): their secrets (only the hash is stored) and the private socket, which listens only while one is on. What a connection may do, its limits per hour, its folders and its record are `Scopes`. A connected program may name a call's folder (`actions.Placer`); whatever looks at a folder goes through `looks`, as a drive can hang. `connect/pipe` is what `cullsnap mcp --connection <id>` runs (main() calls it early); it imports little beyond the standard library and sends the secret only into a folder and to a program of this user; `connection/` holds the types
  connect/cli/       — The commands of `cullsnap` for the person's own programs, generated (the program itself does not exist yet)
  review/            — What assistants and connected programs put before the person: suggested marks (compared with the photos on every read; nothing is marked until the person applies, through `ChangeMarks` with `Proposal`), offers and requests. Implements `actions.Desk`. Must not import `storage`
  suggest/           — The types of a stored suggestion, apart so that `review` needs no database package
  permission/        — What the person allows each caller, and the pure gate `Decide`. No session or connection in it
  assistant/         — The conversation with an assistant about one folder (`app/agents.go` wires it; its methods refuse unless `CULLSNAP_AGENTS=1`): turns, the `actions.Scope` and `review.Turn` its tools see, limits, the events for the window, the record. Gets its program from `Deps.Prepare`. Must not import `storage`
  boundaries/        — Only a test: which packages each kind of AI (own models, provider, assistant, connected program) must never import. A new AI package gets a rule there
  agent/             — AI agents (not yet used by the app): the package itself is what the app sees of them (Runner, Conversation, Session with its states and limits, Prepare, which writes an agent's own home anew and builds its environment); acp/ (runs an agent over the Agent Client Protocol, the only code that knows that SDK; it refuses every permission that is not for a CullSnap tool, going by the agent's metadata and never by a title, and ends the conversation when another tool ran anyway; `Lockdown.Recognise` names the rule, and a new agent needs one verified with the real program); bridge/ (the `--agent-bridge` process an agent starts; standard library and `reread` only, and main() calls it first), toolserver/ (private Unix socket with a secret per listener, and the MCP server over it, the only code that knows the MCP SDK), proc/ (starts an agent's program with a built-up environment and ends everything it started), catalog/ (the known agents with their pins, embedded `catalog.json`, written only by `go run ./tools/agentcatalog`), install/ (downloads an agent against the pins and checks the whole folder before every start; `heldInstalls` lists those CullSnap may not install), conformance/ (tries the real agent programs with a stand-in model and a planted configuration; the "Agents" workflow runs it for the pins on agent changes and nightly also for the newest releases. A catalog entry is offered on a system only where this passes; run by hand with `CULLSNAP_CONFORMANCE="codex gemini"`, on a computer with nothing of worth, because it runs other companies' programs)
  cloudsource/       — Cloud framework: OAuth2 PKCE, token store (keychain + AES-256-GCM), mirror manager
    providers/       — googledrive/ (REST API), icloud/ (osascript + Photos.app)
  device/            — USB detection + Image Capture import (macOS), platform build tags
  scanner/           — Directory walker (jpg/png/heic/raw/video)
  image/             — Thumbnail generation + disk cache, HEIC conversion branch
  raw/               — RAW decoder: TIFF IFD (CR2/NEF/ARW/DNG/ORF/RW2/PEF/NRW/SRW), BMFF (CR3), RAF
  paths/             — The only code that knows where data is kept (config, cache, runtime, Pictures)
  jobs/              — The list of background work that the window shows (progress, stop, result)
  imports/           — Rules for the folder imported photos go to (checks, writability, sync folders), and the one-time move of earlier imports out of the cache (journal in import_moves; a source file is deleted only right after a byte comparison)
  media/             — Media server for the app's pages (127.0.0.1): secret per start, folder allowlist, HEIC singleflight
  heic/              — HEIC/HEIF: sips (macOS), else own container reader + FFmpeg (FFmpeg alone returns one tile of a phone photo)
  dedupe/            — dHash perceptual hashing, multi-factor quality scoring + AI score blending (60/40)
  shots/             — Which files belong to one shot (RAW + JPEG, .xmp edit files, Live Photo video). Ask here before moving or copying a photo
  filemove/          — Moves the files of a shot into a subfolder and back: never replaces a file, all or none, recorded before each move
  export/            — Copies shots to a folder with their .xmp files and Live Photo video, all or none, video trim
  sidecar/           — Finds, reads, creates and replaces the .xmp file of a photo on disk
  xmp/               — Star rating inside .xmp bytes: only the rating's bytes change, what is not understood is refused
  storage/           — SQLite (modernc.org/sqlite, pure Go) — config KV, selections, ratings, cloud data, VLM tables (vlm_scores, vlm_rankings, vlm_ranking_groups, vlm_token_usage)
  video/             — FFmpeg provisioning, trim, thumbnails
  provision/         — Downloads and verifies runtime binaries (FFmpeg, ONNX Runtime) against pinned SHA-256 hashes
  hiddenexec/        — Starts console helpers without a visible window on Windows
  netguard/          — Runs web requests that may take any time but must not stall
  reread/            — Reads of a local socket that notice its end on Windows, which can miss a close; used by both ends of both socket servers after the greeting
  safely/            — Turns a panic in background work into an error, so that it can't end the app
  updater/           — Auto-update: state machine, GitHub releases, ECDSA+SHA256 verification
  logger/            — Logging
  macmenu/           — Points Undo and Redo of the Mac's Edit menu at the page (menu:undo, menu:redo)
  logo/              — The drawing of the logo, from which `go run ./tools/logo` writes every icon file and the shapes of the page's `ui/Logo`. Not used by the app. Never edit an icon file by hand, a test compares them
  licences/          — The licence texts of the Go modules in the app (tools/golicences writes them). A licence it does not know, the GPL family included, stops it: ask the person
  budget/            — Spending limits for AI providers: the worst case is reserved in the database before a request is sent
  secrets/           — Provider API keys, in the system keychain or in memory only, never in a file or log
  outbound/          — Makes the only copy of a photo that may leave the computer, without metadata
  llm/               — Asks AI providers with the person's own key: one guarded transport, errors, profiles, prices, connection test, retry rules, and conversations with tools (`Chatter`, for the assistant; a cut off answer runs no call, and a call that `CheckCalls` refused must be answered, never run). openaicompat/ and anthropic/ are the adapters (anthropic/ sends the model's blocks back exactly as they came, its sealed thoughts among them), providers/ puts them together, llmtest/ is the fake server, conformance/ (build tag) tries real keys by hand
  model/             — Shared types
  scoring/           — AI scoring: plugin architecture, ONNX Runtime (purego), face detection (YuNet), face recognition (AuraFace), sharpness (Laplacian), pipeline orchestrator, agglomerative clustering
  describe/          — What describing and ranking photos means, here or elsewhere: requests and answers, prompts, answer schemas, the parser. No provider, key or money; describe/provider/ asks the person's AI provider (with budget and outbound)
  vlm/               — CullSnap's own description model: Gemma 4 via llama.cpp/MLX subprocess, manager state machine, hardware probe, model registry, provisioner
frontend/src/
  App.tsx            — Main screen: only composes hooks and components
  shell/             — The frame: Toolbar, SourceList (sidebar), resizable panes (Shell knows nothing about photos), saved through SaveLayout, not localStorage. Status line and Activity show the backend's jobs through jobsStore.ts, which is not React state, so that progress renders neither grid nor photo
  styles/            — tokens.css (the only file with colour values; contrast is tested) and base.css
  gallery/           — The app with a stand-in backend, for interface tests only (frontend/interface/). A new backend call on a pictured screen needs an answer in fakeBackend.ts
  compat.ts          — Functions the macOS 12 web view lacks; vite.config.ts builds for Safari 15
  welcome/           — The view without an open folder (recent shoots), folder drop, the line with the main keys
  grid/              — The photo grid: virtualised cells with keyboard and screen reader access; gridLayout.ts is pure. A group of similar shots is one cell (stacks.ts is pure, hooks/useStacks holds which are open)
  loupe/             — The large view. usePictures draws the sharpest picture that is already decoded (screen size, the original only for 100%) and keeps at most five ready; zoom goes by the size in photo_info, not by the loaded picture. With the layout's `strip` set, Filmstrip stands in for the grid; `canvas` is the background behind the photo (canvas.ts)
  add/               — The one sheet to add photos (folder, device, cloud). useImports outlives it: it starts imports and downloads and reports their end
  command-box/       — The command box (Cmd/Ctrl+K) and the sheet of shortcuts (?). match.ts is the search, pure
  inspector/         — The Info tab of the inspector: histogram, camera, file and the AI's opinion with a reason (reason.ts holds every phrase and its limit). One GetPhotoDetails call for the photo rested on, none while the tab is closed
  compare/           — Two to six photos side by side with one zoom for all (C), in the place of the photos; also the review of similar shots, group by group (K keep, N next, the confirmation of the move). rules.ts holds the pure rules (which photos, what Enter rejects, what a move takes, which panes load originals)
  people/            — The People view (rename, merge, hide, "best first" per person) in the place of the photos, and the faces of the current photo at 100% in the inspector (GetFaceCrops)
  export/            — The export sheet: what, where, which files come along (SetSetting saves a switch), and the export it starts
  cloudai/           — Own AI keys: who describes photos (settings block, provider and consent sheets) and the run sheet. runRequest.ts is the one entry for every analysis start (ESLint keeps RunAIAnalysis out of other files)
  assistant/         — The assistant's conversation (not in the app yet): assistantStore.ts (outside React state; the backend's agent:* events, types.ts), Markdown of the assistant drawn without HTML (parseMarkdown.ts is pure and bounded; https links only, shown whole), cards for suggestions, requests and limits
  usage/             — AI use, always visible: the status-line item and its panel, and "Token use" in Settings. usageStore.ts is outside React state like jobsStore.ts; what the item says is worked out in summary.ts (pure). The backend counts in internal/app/ai_usage.go, one usageSource per kind of AI
  settings/          — The settings view in the place of the photos, with search. settings.ts lists every setting; each saves at once through SetSetting
  components/        — AboutModal, AIOnboardingModal, SystemStatus, DeviceToast, etc. Messages are toasts (ui/Toast, useToast)
                       licences*.json (the About window's licence texts) are generated, and a test fails until they are renewed: `cd frontend && node scripts/licences.mjs` after an npm change, `go run ./tools/golicences` after a go.mod change
  filters/           — Which photos the grid shows, and in which order: the chips in the toolbar; filtering.ts is pure
  hooks/             — React hooks. useShoot puts the folder together (useFolder, useMarks, useActivePhoto, useDuplicates); also useAIResults, useAIRun, usePhotoFilters, useDialogs, useStartup, useShortcuts, useHistory, useTheme, useBackendEvent, useZoom, useModelCheck
  history.ts         — The steps undo can take back, per file. useMarks records them; make several marks one step with marks.asOneStep
  guide/             — The guide in the app (F1, Help menu). pages/*.ts holds the text, and each page lists the commands, settings, `App` methods and files it explains; check with `scripts/guide.ts`. `notExplained.ts` holds what needs no page, with the reason. A dialog or view names its page with `guide` / `data-guide`
  commands.ts        — Every command and its keys. The key handlers and the README table come from it: add a key here
  theme.ts           — The saved theme choice (dark, light, follow system), read before the first draw
  main.tsx           — React entry point
  backend.ts         — The backend's types by name. Nothing else imports `wailsjs/go/models` (ESLint), so a type that moves to another Go package changes one line
frontend/wailsjs/    — Generated Wails TS bindings (MUST be committed — CI runs tsc before wails build)
```

## Key Patterns

- **Media server** bound to 127.0.0.1 with directory allowlist and a secret per start. Build its URLs with `mediaURL()` in the frontend, and never log them or add CORS headers
- **Content-Security-Policy** (`internal/media/policy.go`, not in `make dev`; on Linux only with WebKitGTK 4.1, which `scripts/wails.sh` picks when installed): the page loads scripts from the app only and connects to the app and the media server only. A new outside address (a picture, a request) has to be added there, or the built app blocks it and logs "content security policy" in cullsnap.log. The interface tests do not see the policy, so try such a change in a built app
- **Imports folder** holds the user's originals: nothing may delete or replace files in it. The one exception is an `.xmp` file whose star rating changes (`internal/sidecar`)
- **Star ratings and `.xmp` files** (`internal/ratings`): the database is written first, then one worker makes file and database agree by what the file last said (`rating_sidecars`). Whatever moves or copies shots takes `App.locks.Files`, asks `DriveStalled` and calls `WriteWaiting` first
- **Moved photos**: duplicates and rejects go into `filemove.DuplicatesFolder` / `RejectsFolder` beside them. Walks that list photos skip both (`filemove.IsOwnFolder`), and each kind of move is undone on its own. Their flags and ratings stay at the original path; `store.MovePhotoData` follows a new name
- **Groups of similar shots** (`internal/moves/similar.go`) are stored by the search and compared with the disk each time they are read. `MoveDuplicates` takes only unchanged photos of a stored group, takes all their files along and leaves at least one photo of every group. The person's picks and stars count before the search's suggestion (`preferMarked`, on every read)
- **RAW+JPEG as one photo** is how photos are shown (`frontend/src/shots.ts`, `hooks/usePairs.ts`, layout `pairs`, and `internal/shoot` for callers without a window): the database keeps marks per file, so write a mark of a shown photo to both files
- **Viewer** uses direct `<img src>` URLs, NOT fetch->blob (WKWebView cross-origin issue)
- **Version embedding**: `-ldflags "-X main.version=vX.Y.Z"` in Makefile and release.yml
- **HEIC conversion** uses `singleflight` to dedup concurrent requests
- **Dedup hashes/quality scores** computed from 300px cached thumbnails (not originals) for USB drive perf
- **Platform build tags** on device/ and heic/ packages for cross-platform compilation
- **No CGO**: All inference (ONNX, future VLM) uses purego or external subprocesses. Keeps cross-compilation clean and CI simple
- **External binary pattern**: FFmpeg and ONNX Runtime are provisioned at runtime to `~/.cullsnap/`. New runtimes (llama-server, MLX) follow this same pattern. Never run or load a downloaded file that has not matched a pinned hash, including one already on disk: use `provision.Ensure`, `ModelManager.VerifiedPath` for ONNX models, and `internal/vlm/verify.go` for the photo description engine

## A feature is an action

Whatever a person can do in the window has an entry in `internal/actions`, with its effect, its exposure to assistants and to connected programs, and why it is closed if it is. A new exported method of `App` without one fails the build. Open an action with `actions.Open`, which takes both kinds of caller; close it with `actions.Closed` and a reason. Never open an action to save time: closed is the default, and opening one is a decision that names its guard.

After changing the list run `make generate` and commit `internal/actions/testdata/tools.json`, `internal/connect/cli/commands_gen.go` and `docs/automation.md`; CI fails if they are stale. Never write a tool or a command by hand. Don't rename or remove a tool, a parameter or a field of an answer, or make a parameter required, without raising `actions.ToolsVersion`: people's scripts depend on them.

## AI Scoring

- **Plugin architecture**: `ScoringPlugin` interface, `Registry` for registration, `Pipeline` for orchestration
- **Eye check** (`internal/scoring/eyes*.go`): MediaPipe face mesh and blendshapes (Apache-2.0) on the faces YuNet found. Advisory only ("eyes may be closed" / "unsure"): never let it change a score or ranking. Its two models are embedded from `eyemodels/`, made from Google's file by `tools/eyemodels/convert.py` (never edit or download them; a new conversion needs new hashes). Misses on real photos are not measured
- **ONNX Models**: YuNet (face detection, ~230KB, MIT), AuraFace v1 (face recognition, ~260MB, Apache-2.0). InsightFace models are non-commercial, do not use them
- **VLM Models**: Gemma 4 E4B (~5.6GB) / E2B (~3.8GB), each a GGUF plus an image projector (`mmproj`) — downloaded at runtime, managed by `internal/vlm/`. URLs name an exact Hugging Face revision, never `main`
- **Runtime**: ONNX Runtime via `github.com/shota3506/onnxruntime-purego` — no CGO, downloads `.dylib`/`.so` at runtime
- **Worker pool**: `NumCPU/2` goroutines, bounded 1-8, shared ONNX sessions with per-model mutex
- **Model memory**: The ONNX models are only loaded while photos are scored (`onnxModel`), and `Pipeline.Unload` frees them before the VLM starts. Freed native memory must be handed back with `returnFreedMemory`, or it grows with every analysis
- **Score weights**: User-configurable (aesthetic/composition/sharpness/face), persisted to config KV, auto-normalized. The overall score is computed when it is read, from the measured parts only, where a stored 0 means not measured
- **VLM pipeline**: Stage 4 (individual scoring) + Stage 5 (pairwise ranking) run after ONNX stages. Adaptive threshold sends only top-N photos to VLM
- **VLM runtime**: Manager state machine (8 states), dual backends (llama.cpp + MLX), idle timeout, crash recovery with exponential backoff
- **Face clustering**: Agglomerative by mean cosine similarity, threshold 0.35 (measured with AuraFace). Faces beyond 2000 join the closest group. Names, merges and hidden people carry over to the next analysis
- **Rankings**: Stored by person label. `removeOutdatedRankings` drops those that no longer match a person's photos, so call it after grouping faces
- **Changed photos**: A score stores the size and exact date of its file. Any difference analyzes the photo again and drops its description
- **New models**: Every score stores the names of the models that made it (`Pipeline.Provider`), and photos are analyzed again once when a new name is available. Give a replaced model a new `ModelSpec.Name`
- **Platform**: macOS, Linux and Windows (ONNX via purego). `third_party/onnxruntime-purego` is a copy with Windows support (see its `CULLSNAP.md`). Windows needs the Visual C++ Redistributable, which the app names in its error message. Photo descriptions (VLM) have no Windows engine
- **Models stored**: `~/.cullsnap/models/` (ONNX + GGUF), ONNX Runtime lib in `~/.cullsnap/lib/`, llama-server in `~/.cullsnap/bin/<llama.cpp build>/`

## Gotchas

- **`window.confirm()`/`alert()`/`prompt()` DO NOT WORK** in Wails WKWebView — return false silently. Use inline confirmation dialogs
- **Formatting**: Use `golangci-lint fmt`, NEVER standalone `gofumpt` — version mismatch causes CI failures
- **Import ordering**: golangci-lint v2 wants `cullsnap/*` alphabetically mixed with stdlib; aliased imports in separate group
- **Commit hook**: `commit-msg` hook blocks AI attribution (Co-Authored-By AI lines). Enforced
- **Wails TS bindings** (`frontend/wailsjs/`) must be committed — CI needs them for `tsc`
- **Starting console programs**: Use `hiddenexec.CommandContext`, not `os/exec` — otherwise Windows opens a visible console window per launch. Enforced by `TestNoVisibleConsoleLaunches`
- **Dropped files** arrive through Wails' `OnFileDrop`, not HTML5 events (`src/welcome/useFolderDrop.ts`). `DisableWebViewDrop` stays off on Windows, where it keeps drops from reaching the page
- **`GetRecentShoots` never touches a recent folder** (its drive can hang): what a card shows is recorded when a folder is scanned (`recent_shoots`)
- **Cmd/Ctrl keys of menu entries** belong to the application menu (`buildAppMenu` in `main.go`), which sends the page a `menu:*` event. Don't listen for those in the page too (Cmd+A and Cmd+D have no entry of their own and stay in `useShortcuts`)
- **Dialogs must set `aria-modal="true"`** — the culling shortcuts stay active behind any dialog that does not (`frontend/src/shortcuts.ts`). A view that covers the photos sets `data-takes-keys`
- **A new setting** needs an entry in `appSettings` (Go), in `settings.ts` and in `controls.tsx`; a test fails for a value of AppConfig that the list lacks
- **Every feature needs a place in the guide** (`frontend/src/guide/pages/`): the build fails for a command, setting, `App` method or file with visible words that no page lists, for a page that names a label or key that is gone, and when words on screen changed. Then read the named pages, correct them and run `npm run guide:reviewed`. Don't run it without reading: it is the only check of whether the text is true. A change of behaviour that changes no word on screen is not noticed, so update the page yourself
- **Wails' `EventsOff(name)`** removes the listeners of every component for that event. Subscribe with `useBackendEvent` (`frontend/src/hooks/`), or keep the function `EventsOn` returns. ESLint forbids `EventsOff`
- **Interface errors** reach `cullsnap.log` through `reportError` (`frontend/src/errorLog.ts`); `console.error` alone is invisible to users
- **SanitizeID** must reject "." and ".." to prevent path traversal via public Wails endpoints
- **Database schema changes**: Append a step to `upgradeSteps` in `internal/storage/upgrade_steps.go`. Never edit, reorder or remove one. A step may only add tables, columns or indexes, because released versions must still open the file. `NewSQLiteStore` backs the file up first and runs all missing steps in one transaction
- **VLM JSON parsing**: Non-greedy regex `\{.*?\}` breaks on nested objects — use brace-depth counting (`extractFirstJSONObject`)
- **SQLiteStore mutex**: Every write method MUST acquire `s.mu.Lock()` — a missing one was a review finding
- **VLM pipeline slice passing**: Pass full `toScore` slice to VLM stages, not `toScore[:scored]` — `scored` is an atomic counter, not an index
- **App.Shutdown()**: Must call `vlmManager.Close` before it closes `vlmEvents`, and wait for all work before the database closes. Wails never cancels its own context
- **Bound methods**: Every exported method of `App` can be called by the window, also before `Startup` is over. After a panic Wails never answers the call. Methods that take time start with `ctx, end, err := a.begin("...")` and `defer end(&err)`
- **In `internal/app`**: `a.runInBackground` instead of `go`, `a.emit` instead of `EventsEmit`, and `a.config()` to read settings, a snapshot that must not be changed. The wrappers are `internal/work.Host`; whatever moves or copies shots takes `a.locks`
- **Long work is a job**: `job := a.jobs.Start(...)` then `defer job.Finish(ctx, &err)`, so that it shows in the window's list and always ends. An error meant for the user is a `userError`

## CI (GitHub Actions)

- **ci.yml**: lint (golangci-lint v2.16.0 from source, main.go and internal/), test (race + coverage >= 53% on Linux, race on macOS + Windows), build (also checks frontend/wailsjs is current), frontend-lint (tsc), security (govulncheck + gitleaks)
- **release.yml**: Wails build (mac/windows/linux), extract macOS binary, SHA256 checksums + ECDSA signature, GitHub Release, homebrew-tap update
- **Go 1.26**, Node 22

## Code Style

- golangci-lint v2 config in `.golangci.yml` — gofumpt formatter, gosec/gocritic/staticcheck enabled
- gosec exclusions documented inline (G107, G110, G115, G204, G301, G302, G304, G401, G501) — all justified for desktop app context
- Always include debug logging in new code
- Test files excluded from gosec/errcheck

### Comments

Write a comment only when the code cannot say it. Keep:

- why something surprising is done
- a safety, security or threading condition
- licence notices
- directives that tools read: `//go:build`, `//go:embed`, `//go:generate`, `//nolint` with its reason, ESLint and TypeScript directives
- a short doc comment on Go packages and exported Go names (no linter asks for it, so look for it in review)

Don't restate the code, tell its history (git does that), or mark sections that a name already shows. Keep each comment as short as its reason allows. In a generated file, change the comment in its generator.

### Where tests live

- **Go**: `x_test.go` beside `x.go`. A folder is a package in Go, so only a test in the same folder reaches what is not exported, and `_test.go` files are never built into the app. Don't export something only so that a test elsewhere can reach it
- **Frontend**: `X.test.ts(x)` beside `X.ts(x)`
- **Tests across several parts** may have a folder of their own: a package below `internal/` that holds only tests (such as `internal/boundaries`), so that `go test ./internal/...` runs it, and `frontend/interface/` for the whole interface
- Test data goes into `testdata/` of the package that reads it

## Model Selection for Token Optimization

Route tasks to the lowest-cost model that maintains quality. Do not default to Opus.

| Task | Model | Why |
|------|-------|-----|
| File searches, simple renames, formatting fixes, grep/glob lookups | **Haiku** | Mechanical work, no reasoning needed |
| Everyday coding, bug fixes, refactors, tests, docs, PR reviews | **Sonnet** | Handles ~90% of dev tasks without compromise |
| Complex architecture, multi-file system design, deep cross-codebase reasoning, zero-shot problem solving | **Opus** | Only when Sonnet would need multiple attempts |

**Rules:**
1. **Start low, escalate on failure.** Try Sonnet first for coding tasks. Only escalate to Opus if the task requires synthesizing 10+ files or deep architectural reasoning.
2. **Use Haiku for subagents** doing mechanical work: file searches, simple code generation, formatting, data extraction.
3. **Use Sonnet for subagents** doing code review, test writing, or moderate refactoring.
4. **Reserve Opus for the main agent** when orchestrating complex multi-step plans or when a subagent's Sonnet-level output was insufficient.
5. **Keep prompts lean.** Use XML tags for structure. Skip conversational filler. Request concise output ("3-bullet summary" not "a summary").
