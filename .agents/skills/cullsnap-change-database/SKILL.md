---
name: cullsnap-change-database
description: Change the layout of CullSnap's SQLite database safely. Use before any new table, column or index, and before any edit in internal/storage that touches the schema.
---
# Change the database

Older versions of CullSnap must still open the file, and a step that has run on someone's computer never runs again there.

1. Append one step to `upgradeSteps` in `internal/storage/upgrade_steps.go`. Never edit, reorder or remove one.
2. A step may only add tables, columns or indexes. A new column needs a default that older code can live with.
3. Check on `main` that no other change took the same place in the list. If one did, yours goes after it.
4. `NewSQLiteStore` makes a backup of the file first and runs all missing steps in one transaction. Don't open a transaction of your own in a step.
5. Every method that writes takes `s.mu.Lock()`. Several changes that belong together share a transaction.
6. Test the step with a database of a release: see `internal/storage/upgrade_releases_test.go`. Test the methods with a real file in `t.TempDir()`.
7. Say in the pull request what the step adds and that older versions can still open the file.
