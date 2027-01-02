# CullSnap

CullSnap is a desktop app for culling photos and videos: a Go backend and a React window, joined by Wails v2. It runs on macOS, Windows and Linux. People trust it with their only copies of photos, so losing or changing a file is the worst mistake possible here.

This file holds the house rules for everyone who changes CullSnap, people and AI agents alike. It is the one source: `CLAUDE.md` and `GEMINI.md` only point to it. Details are in `.agents`, and you read them when the work needs them.

## Read before you change

| You are about to | Read |
| --- | --- |
| write or move Go code | [coding standard](.agents/standards/coding.md), [architecture standard](.agents/standards/architecture.md) |
| design something new | [engineering and design patterns](.agents/standards/patterns.md) |
| write tests | [testing standard](.agents/standards/testing.md) |
| touch downloads, keys, the network, programs or paths | [security standard](.agents/standards/security.md) |
| find where something lives | [map of the Go code](.agents/context/code-map.md), [map of the window](.agents/context/window.md) |
| touch photos, marks, ratings, moves, imports or export | [photos on disk](.agents/context/photos.md) |
| touch AI scoring, descriptions, providers, assistants or the list of actions | [AI in CullSnap](.agents/context/ai.md) |
| touch startup, shutdown, jobs, Wails or something of one system | [the running app](.agents/context/running-app.md) |
| look up a version, script or job of CI | [facts of the build](.agents/context/build-facts.md) |

How these files are kept up to date is in [.agents/README.md](.agents/README.md).

## Skills

Step by step guides for work that has many places to forget, in `.agents/skills`:

- `cullsnap-add-feature`: a new thing a person can do in the window
- `cullsnap-add-setting`: a new setting
- `cullsnap-change-database`: a change of the database layout
- `cullsnap-change-window`: anything visible
- `cullsnap-finish-change`: before every pull request
- `cullsnap-prepare-release`: checks and a rehearsal; publishing is the maintainer's decision

## Commands

```bash
make dev                     # Run the app with hot reload
make test                    # Go tests
make lint                    # go fmt and go vet. CI also runs golangci-lint
make generate                # After changing internal/actions, a package comment, a skill or the build
make build                   # Generate, lint and build. VERSION=vX.Y.Z for a release build
golangci-lint fmt ./internal/...         # Format Go code
golangci-lint run . ./internal/...       # Lint as CI does
bash scripts/wails.sh generate module    # Renew frontend/wailsjs after a change of a bound method or type

cd frontend && npm ci                    # Install
cd frontend && npx tsc --noEmit          # Type check
cd frontend && npm test                  # Vitest and React Testing Library
cd frontend && npm run lint              # ESLint with the hooks and accessibility rules
cd frontend && npm run guide:check       # Is every feature in the guide?
scripts/interface-tests.sh               # Pictures, accessibility and old web engines, in Docker
```

Set `CULLSNAP_DATA_DIR` to an absolute folder of your own whenever you run or build the app: a build starts it briefly, and without this it opens your real CullSnap data. Sign-in tokens (keychain) and the system's temp folder are not redirected.

## Do

- Keep each change small, and only about its subject. Moving code and changing it are two changes.
- Put a feature into a service package below `internal`, and keep methods of `App` thin.
- Give every feature an entry in `internal/actions`, a place in the guide and tests.
- Wrap errors with what failed (`fmt.Errorf("failed to read the list: %w", err)`) and tell the person in words they understand.
- Log what new code does at debug level, without paths of private folders, keys or addresses of the media server.
- Write comments only where the code can't say it (see the coding standard).
- Say honestly in a pull request what you did not test.

## Don't

- Don't delete, replace or overwrite a person's photo. Files move, whole shots at a time, and every move can be undone.
- Don't edit generated files. `.agents/generated-files.json` lists them with the command that makes each.
- Don't use cgo, `panic` as control flow, or `os/exec` directly (use `hiddenexec.CommandContext`).
- Don't run or load a downloaded file that has not matched a pinned hash. Only CullSnap's own updates are checked by signature instead.
- Don't send anything off the computer that the person has not agreed to. Don't add telemetry.
- Don't use `window.confirm`, `alert` or `prompt`: they return at once without asking in Wails.
- Don't edit, reorder or remove a step in `upgradeSteps`.
- Don't rename or remove a tool, parameter or field in `internal/actions` without raising `actions.ToolsVersion`.
- Don't add a dependency with a licence of the GPL family without asking the maintainer, and no model for non-commercial use only.
- Don't skip, weaken or delete a test to make a check pass.
- Don't run standalone `gofumpt`: its version differs from the one in golangci-lint.
- Don't publish a release, push a version tag or change what `docs/privacy.md` promises without the maintainer's yes.

## Commits and pull requests

- Conventional commits (`feat:`, `fix:`, `docs:`, `chore:`), because the changelog is made from them. Write the subject for a person who uses the app.
- No `Co-Authored-By` line for an AI.
- Fill in the pull request template. Required checks: Lint, Test, Build, Frontend Lint and Security Scan. Interface and the tests on macOS and Windows must pass too.
