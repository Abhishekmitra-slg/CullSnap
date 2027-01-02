---
name: cullsnap-add-feature
description: Add something new that a person can do in CullSnap, from the backend service through the list of actions and the window to the guide. Use for any new feature, command or exported method of App.
---
# Add a feature

Read `.agents/standards/architecture.md` first. If the feature touches photos, read `.agents/context/photos.md`. If it touches AI, read `.agents/context/ai.md`.

1. **Service.** Put the work into a package below `internal`, new or existing. Give a new package a comment that says what it is for. Write its tests with it.
2. **Method of `App`.** Keep it thin: `a.begin`, `defer end(&err)`, call the service. If it takes longer than a moment, make it a job with `a.jobs.Start`.
3. **Action.** Add the method to `internal/actions/list.go`. Use `actions.Closed` with a reason unless the task says that assistants or programs may use it. Opening one is a decision of its own.
4. **Generate.** `make generate`, then `bash scripts/wails.sh generate module` with `CULLSNAP_DATA_DIR` set to a new folder. Add new types to `frontend/src/backend.ts`.
5. **Window.** Follow the skill `cullsnap-change-window`. A new command or key goes into `frontend/src/commands.ts`.
6. **Guide.** Explain it on a page in `frontend/src/guide/pages`, and list the command, method and files there.
7. **Finish** with the skill `cullsnap-finish-change`.

Before you call it done, ask: what happens if the app closes in the middle, if the drive is gone, if the folder holds 20,000 photos, and if the person presses the button twice?
