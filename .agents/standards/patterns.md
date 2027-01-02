# Engineering and design patterns

The patterns CullSnap uses, each with the place to copy from. Prefer one of these to a new one.

## In the backend

| Pattern | When | Where to look |
| --- | --- | --- |
| **Thin method over a service** | Everything the window calls | `internal/app/export_methods.go` over `internal/exporting` |
| **Interface at the consumer** | A service needs something of another | `RatingWriter` in `internal/moves` |
| **Record before you act** | Anything that changes files and may be cut off by a crash | `internal/filemove`: each move is in the database before the file moves |
| **All or none** | Several files belong together | `internal/shots` says which, `internal/filemove` and `internal/export` keep them together |
| **Reserve, then settle** | Something costs money or has a limit | `Reserve` and `Settle` in `internal/budget` |
| **Plan, confirm, act** | A large change of the person's files | `PlanRejects` in `internal/moves`: the plan is shown, and only what it listed moves |
| **Ask the disk again** | Stored knowledge about files | Groups of similar shots are compared with the disk at every read |
| **One list, everything else generated** | The same fact is needed in several forms | `internal/actions` makes tools, commands and their reference |
| **Cases shared by two languages** | Go and TypeScript need the same rule | `internal/shoot/testdata/pairs.json`, read by both tests |
| **Plugins in a registry** | Another measurement of a photo | `ScoringPlugin` and `Registry` in `internal/scoring` |
| **Adapter behind one transport** | Another provider's API | `internal/llm/openaicompat` and `internal/llm/anthropic` |
| **State machine** | A process or download with many states | `ManagerState` in `internal/vlm`, `State` in `internal/updater` |
| **One flight for equal requests** | The same slow result asked for twice | `singleflight` in `internal/media` |
| **Long work is a job** | Takes longer than a moment | `internal/jobs`: progress, stop and result in one list |
| **Refuse what you don't understand** | Files of other programs | `internal/xmp` changes the bytes of a rating and nothing else |

## In the window

| Pattern | When | Where to look |
| --- | --- | --- |
| **Pure rules apart** | Any decision that can be worked out | `src/compare/rules.ts`, `src/grid/gridLayout.ts` |
| **Hook keeps, component shows** | State of a feature | `src/export/useExportSheet.ts` |
| **Store outside React** | Events come often and few parts need them | `src/jobsStore.ts`, `src/usage/usageStore.ts` |
| **One door** | A step that must never be skipped | `src/cloudai/runRequest.ts` starts every analysis; ESLint keeps others out |
| **One step for undo** | Several marks belong together | `asOneStep` in `src/hooks/useMarks.ts` |
| **Draw only what is seen** | Long lists | `src/grid`, with `@tanstack/react-virtual` |

## Engineering habits

- **Make mistakes impossible before you document them.** A type, a test or a lint rule beats a paragraph. Write the paragraph only for what none of them can hold.
- **The safe answer is the default.** Closed until opened, refused until allowed, stopped on doubt.
- **Measure before you choose**, and write the numbers where the choice is. This counts most for AI models and speed.
- **A check has to be able to fail.** Break the code once and see the test fail before you trust it.
- **Fix the cause.** If the cause is out of reach, say so in a comment at the workaround.
