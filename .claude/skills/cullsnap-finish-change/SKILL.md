---
name: cullsnap-finish-change
description: Check and hand over a change of CullSnap. Use before every commit that goes into a pull request, to renew generated files, run the right checks and correct the house's own documents.
---
# Finish a change

1. **Read your own diff.** Is every line about the subject? Are comments there only where the code can't say it? Is anything left from trying things out?
2. **Renew what is generated**, as far as you touched its source:
   - `make generate` for actions, package comments, skills and the build
   - `bash scripts/wails.sh generate module` for methods and types of `App`, with `CULLSNAP_DATA_DIR` set to a new folder
   - `go run ./tools/golicences` after a change of `go.mod`, and `node scripts/licences.mjs` in `frontend` after one of its packages
3. **Correct the documents.** Search for what you changed: `git grep -n <name> -- AGENTS.md .agents README.md`. If a sentence is no longer true, change it in this pull request. The check finds names that are gone, not sentences that became wrong.
4. **Run the checks once, after the last edit:**

   ```bash
   golangci-lint fmt ./internal/...
   golangci-lint run . ./internal/...
   make test
   cd frontend && npm run lint && npm test && npm run build
   ```

   Leave out the half of the project you did not touch. `npm run build` checks types and the guide too.
5. **Commit** in the form of conventional commits, without a co-author line for an AI.
6. **Pull request.** Fill in `.github/PULL_REQUEST_TEMPLATE.md`. Say what changes for the person who uses the app, and what you did not test, such as a system or a device.
7. **Security.** If the change touches downloads, keys, the network, other programs, paths or hooks, go through `.agents/standards/security.md` and say in the pull request what you checked.
