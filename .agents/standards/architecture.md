# Architecture standard

## The shape

```text
window (frontend/src)  →  App (internal/app)  →  services (internal/<feature>)  →  storage, files, models, network
        ↑________________ events, media server ________________|
```

- **The window** shows and asks. It keeps no truth of its own: what must survive a reload is in the backend.
- **`App`** is the one object bound to the window. A method checks, calls a service and returns.
- **Services** hold what a feature does. `internal/exporting`, `internal/moves` and `internal/ratings` are the examples to follow.
- **`internal/storage`** owns the database. Only `internal/trace` has SQL too, for the record, inside the transactions of `internal/storage`. **`internal/paths`** is the only code that knows where data is kept.

The backend is being split from `internal/app` into services, one package at a time. Put new features into a service from the start. When you move old code, only move it: no changed behaviour, event, error text or database layout in the same pull request. Update `frontend/src/backend.ts`, because Wails names TypeScript types by Go package.

What stays in `internal/app`: startup and shutdown, settings, theme, layout, updates, devices, cloud, scanning and thumbnails.

## A service

```go
// Package <feature> …
type Deps struct {
	Store Store              // only the methods used here, declared here
	Locks *photofiles.Locks
	Jobs  *jobs.List
	Host  *work.Host
}

func New(d Deps) *Service

// The context comes from the Begin of work.Host, which the method of App called.
func (s *Service) Plan(ctx context.Context, dir string) (*Plan, error)
```

```go
func (a *App) Plan(dir string) (_ *feature.Plan, err error) {
	ctx, end, err := a.begin("planning the move")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.feature.Plan(ctx, dir)
}
```

- The package that **uses** an interface declares it, with only the methods it calls.
- A service gets settings through a function it is given, not through `AppConfig`.
- Dependencies go one way. A service never imports `internal/app`.

## Boundaries that tests hold

- `internal/boundaries`: the kinds of AI (own models, provider with the person's key, assistant, connected program) stay apart, so that none reaches another's keys, money or consent. The rules there say who must not import whom. One exception is left, in its list `mixed`: `internal/vlm` still holds the provider's side of descriptions, until that is split off. A new AI package gets a rule there.
- `internal/agent/bridge` imports the standard library only.
- Every exported method of `App` has an entry in `internal/actions`, open or closed with a reason.
- `frontend/eslint.config.js`: one module each for the backend's types, the component library and the start of an analysis.

## Decisions that stand

- **No cgo.** Native libraries are loaded with purego or run as separate programs. This keeps building for three systems simple.
- **Runtimes are downloaded, not bundled** (FFmpeg, ONNX Runtime, llama-server), pinned by hash, into CullSnap's own folder.
- **SQLite in pure Go**, one file, whose layout only grows. An older version of CullSnap must still open it.
- **The window loads photos from the media server** by address, directly in `<img>`. Fetching them into the page fails in the Mac's web view.
- **macOS 12 is the oldest Mac.** The window is built for Safari 15, and `src/compat.ts` adds what that lacks.

A change of one of these is a decision for the maintainer. Propose it with the reasons before writing code.
