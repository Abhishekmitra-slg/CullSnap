# Coding standard

Formatting and most mistakes are left to tools: gofumpt and the linters of `.golangci.yml` for Go, ESLint and TypeScript for the window. This page holds what they can't check.

## Go

- **Names**: short in a small scope, descriptive for a package's variables and interfaces. Say what a thing is in words a photographer would understand.
- **Errors**: check every one, and wrap it with what failed: `fmt.Errorf("failed to save the rating: %w", err)`. Never drop one silently. If ignoring it is right, a comment says why.
- **Errors for the person** are a `userError` in `internal/app`, or have a `UserMessage` method. Everything else is shown as a failure of CullSnap, with the details in the log.
- **No `panic`** as control flow. Background work that could panic runs through `internal/safely` or `a.runInBackground`, because one unrecovered panic ends the app.
- **Context** is the first parameter of whatever can take time, and is obeyed soon.
- **Logging** through `logger.Log`, with a fixed message and key-value pairs: `logger.Log.Debug("export: copied", "files", count)`. New code logs what it does at debug level. Keys, tokens and addresses of the media server never go into the log.
- **Imports**: one group with the standard library and CullSnap's own packages mixed alphabetically, then the other modules. `golangci-lint fmt ./internal/...` does it.
- **Starting programs**: `hiddenexec.CommandContext`, never `os/exec`. Otherwise Windows opens a console window each time. `TestNoVisibleConsoleLaunches` enforces it.
- **Exclusions of gosec** in `.golangci.yml` each have a reason beside them. Add none without one.
- **Simple over clever**: no abstraction for a single use, no option that nobody sets.

## TypeScript and React

- Function components and hooks. A component shows, a hook keeps state, and a rule goes into a plain module that can be tested without React.
- Types of the backend come from `src/backend.ts`, never from `wailsjs/go/models.ts`. Parts of the component library come from `src/ui`.
- Colours only from `src/styles/tokens.css`. Fixed styles go into a CSS module, not into `style`.
- Subscribe to events of the backend with `useBackendEvent`. `EventsOff` would remove everyone's listener.
- Report errors with `reportError`. What only reaches `console.error` is invisible to users.
- Effects clean up after themselves, and an answer that arrives late must not replace a newer one.

## Comments

Write a comment only when the code cannot say it. Keep:

- why something surprising is done
- a safety, security or threading condition
- licence notices
- directives that tools read: `//go:build`, `//go:embed`, `//go:generate`, `//nolint` with its reason, ESLint and TypeScript directives
- a short doc comment on Go packages and exported Go names (no linter asks for it, so look for it in review)

Don't restate the code, tell its history (git does that), or mark sections that a name already shows. Keep each comment as short as its reason allows. In a generated file, change the comment in its generator.

A package comment begins with one paragraph that says what the package is for, because the [map of the code](../context/code-map.md) shows it. A rule that whoever changes the package must know follows in the next paragraph.

## Words on screen

- Plain words, whole sentences, no exclamation marks. Say what happens to the photos.
- The same thing has the same name everywhere, also in the guide.
- A button says what it does ("Move 12 photos"), not "OK".
