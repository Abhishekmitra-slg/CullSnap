# Testing standard

## Where tests live

- **Go**: `<name>_test.go` beside `<name>.go`. A folder is a package in Go, so only a test in the same folder reaches what is not exported, and files that end in `_test.go` are never built into the app. Don't export something only so that a test elsewhere can reach it.
- **Window**: `<name>.test.ts` or `<name>.test.tsx` beside the file it tests.
- **Tests across several parts** may have a folder of their own: a package below `internal` that holds only tests (such as `internal/boundaries`), so that `make test` runs it, and `frontend/interface` for the whole window.
- **Test data** goes into `testdata` of the package that reads it. Photos there are made up or free to publish.

## How

- Table-driven tests with the standard library. `testify` for assertions: `require` for what the rest of the test needs, `assert` for the rest.
- Prefer the real thing in a temporary folder (`t.TempDir()`), a real SQLite file included. Use a stand-in to make a call fail, and for the network.
- Test behaviour through the package's own methods. Name a test after what it proves: "rejects come back after a crash", not "move, second case".
- Every fixed bug gets a test that fails without the fix.
- No sleeping for a fixed time. Wait for a condition, with a limit.
- Tests run on macOS, Windows and Linux, with the race detector. Build paths with `filepath`.
- Tests never touch real data. Set `CULLSNAP_DATA_DIR` for anything that starts the app.

## What runs when

| Command | What |
| --- | --- |
| `make test` | All Go tests |
| `cd frontend && npm test` | The window's tests |
| `scripts/interface-tests.sh` | Pictures, accessibility, idle and the web engines of macOS 12. Needs Docker |
| `CULLSNAP_TEST_MODELS=1 go test -v -run TestRealModels ./internal/app` | Whole analyses with the real models, a 270 MB download |
| `CULLSNAP_TEST_DOWNLOADS=1 go test ./internal/provision` | The pinned hashes against the real files |

The tests in `internal/agent/conformance` run other companies' programs and the ones in `internal/llm/conformance` cost money. Run them only on purpose, as their package comments say.

While you work, run the tests of what you changed. Run everything once at the end. The lowest coverage CI accepts is in the [facts of the build](../context/build-facts.md). It only goes up.
