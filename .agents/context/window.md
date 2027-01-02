# Map of the window

`frontend/src/App.tsx` is the main screen and only puts hooks and components together. Types of the backend come from `frontend/src/backend.ts`.

| Folder | What is in it |
| --- | --- |
| `frontend/src/shell` | The frame: toolbar, sidebar, status line, Activity and the panes. It knows nothing about photos. Saved through `SaveLayout`, not in localStorage |
| `frontend/src/hooks` | Hooks of the whole app. `useShoot` puts the open folder together from `useFolder`, `useMarks`, `useActivePhoto` and `useDuplicates` |
| `frontend/src/grid` | The photo grid: only what is seen is drawn, with keyboard and screen reader access. A group of similar shots is one cell |
| `frontend/src/loupe` | The large view, zoom and filmstrip. `usePictures` keeps at most five pictures ready. Zoom goes by the photo's size, not by the loaded picture |
| `frontend/src/compare` | Two to six photos side by side, and the review of similar shots. `rules.ts` holds the rules |
| `frontend/src/people` | The People view and the faces of the current photo |
| `frontend/src/inspector` | The Info tab. `reason.ts` holds every phrase about the AI's opinion with its limit. It asks for one photo's details, and for none while closed |
| `frontend/src/filters` | Which photos the grid shows and in which order. `filtering.ts` holds the rules |
| `frontend/src/add` | The one sheet to add photos. `useImports` outlives it and reports the end of imports |
| `frontend/src/export` | The export sheet |
| `frontend/src/welcome` | The view without an open folder, and dropping a folder |
| `frontend/src/settings` | The settings view. `settings.ts` lists every setting, and each saves at once |
| `frontend/src/command-box` | The command box and the sheet of shortcuts. `match.ts` is the search |
| `frontend/src/cloudai` | Own AI keys: providers, consent and the sheet before a run. `runRequest.ts` starts every analysis |
| `frontend/src/usage` | AI use in the status line, its panel and the settings |
| `frontend/src/assistant` | The assistant's conversation, not in the app yet. Its Markdown is drawn without HTML |
| `frontend/src/review` | Suggestions of an assistant: their marks in the grid, and the review and applying of them. Not in the app yet |
| `frontend/src/connect` | Settings for the person's own programs, shown only where the backend lets them connect |
| `frontend/src/guide` | The guide in the app. `pages` holds the text, `notExplained.ts` what needs no page and why |
| `frontend/src/components` | Older dialogs and notices, and the licence texts |
| `frontend/src/ui` | The only code that uses the component library: buttons, dialogs, menus, toasts, the logo |
| `frontend/src/styles` | `tokens.css` is the only file with colour values, and their contrast is tested |
| `frontend/src/gallery` | The app with a stand-in backend, for the interface tests. A new call of the backend on a pictured screen needs an answer in `fakeBackend.ts` |

Single files that matter:

- `frontend/src/commands.ts`: every command and its keys. The key handlers and the README's table come from it, so add a key only there.
- `frontend/src/shortcuts.ts`: when the keys for culling are active.
- `frontend/src/shots.ts`: RAW and JPEG as one photo.
- `frontend/src/history.ts`: what undo can take back.
- `frontend/src/jobsStore.ts`: the backend's jobs, outside React, so that progress draws neither grid nor photo.
- `frontend/src/theme.ts`: the theme, read before the first draw.
- `frontend/src/compat.ts`: what the web view of macOS 12 lacks.
- `frontend/interface`: tests of the whole window. They need Docker.

## The guide

Every feature needs a place in the guide. The build fails for a command, setting, method of `App` or file with visible words that no page lists, for a page that names something that is gone, and when words on screen changed. Then read the pages it names, correct them, and run `npm run guide:reviewed`. Never run it without reading: it is the only check of whether the text is true. A changed behaviour without changed words is not noticed, so update the page yourself. A dialog or view names its page with `guide` or `data-guide`.
