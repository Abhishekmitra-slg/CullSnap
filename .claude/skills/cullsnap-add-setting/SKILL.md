---
name: cullsnap-add-setting
description: Add, rename or remove a setting of CullSnap. Use whenever a value in AppConfig or an entry of the settings view changes, because it has to be listed in several places.
---
# Add a setting

First ask whether it is needed. A good default is better than a setting.

1. **Backend.** Add the value to `AppConfig`, its default, and an entry in `appSettings` in `internal/app/settings_methods.go` with `switchSetting`, `numberSetting` or its own check. Refuse values that make no sense.
2. **Services** get the value through a function they are given, not through `AppConfig`.
3. **Window.** Add it to `frontend/src/settings/settings.ts` with a title, a help text and words that find it, and its control to `frontend/src/settings/controls.tsx` under the same id. It saves at once through `SetSetting`.
4. **Assistants.** Add the key to `AskableSettings` only if an assistant may ask for the change. Never for updates, paths, keys or the text for analyses.
5. **Guide.** List it on the page that explains it.
6. **Types.** `bash scripts/wails.sh generate module`, with `CULLSNAP_DATA_DIR` set to a new folder.
7. **Finish** with the skill `cullsnap-finish-change`. Tests fail for a value that one of the lists lacks.

A removed setting stays readable in old databases: ignore it, don't delete it.
