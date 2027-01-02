---
name: cullsnap-change-window
description: Change anything a person sees or uses in CullSnap's window, such as a component, style, word, key or dialog. Covers tokens, accessibility, the guide and the picture tests.
---
# Change the window

Find the folder in `.agents/context/window.md`.

1. **Build from what is there.** Parts come from `frontend/src/ui`, colours from `frontend/src/styles/tokens.css`. Rules go into a plain module with its own test.
2. **Dialogs** use the one in `frontend/src/ui/Dialog` and name their page of the guide. Something that covers the photos sets `data-takes-keys`.
3. **Keyboard and screen readers** reach everything. Focus is visible and returns to where it was. Meaning is never in colour alone.
4. **Old web view.** The app runs in Safari 15 on macOS 12. If you use something newer, check `frontend/src/compat.ts` and the build target in `frontend/vite.config.ts`.
5. **Speed.** Moving to the next photo must not draw the grid again. What changes often stays outside React.
6. **Test** with `npm test` in `frontend`. Test what a person does and sees, not how the component is made.
7. **Guide.** Run `npm run guide:check`. Read every page it names, correct it, and only then run `npm run guide:reviewed`.
8. **Pictures.** If a pictured screen changed, run `scripts/interface-tests.sh --update` and look at every changed picture, light and dark. A new call of the backend needs an answer in `frontend/src/gallery/fakeBackend.ts`.
9. **Finish** with the skill `cullsnap-finish-change`.

A new address outside the computer is blocked in the built app until `internal/media/policy.go` allows it, and the interface tests don't show that.
