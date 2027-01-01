import type { Page } from '../page.ts';

export const start: readonly Page[] = [
    {
        id: 'start',
        group: 'Start',
        title: 'Your first shoot',
        summary: 'From a full memory card to a folder with your keepers.',
        words: 'getting started begin tutorial workflow how to overview quick',
        text: `
1. Press **Open Folder**, or **Add photos** in the sidebar, and choose a folder of photos. Photos still on a phone or camera: see [page:devices].
2. Move with the arrow keys. Press [key:view.cull] to see one photo large, and [key:view.grid] to go back to the grid.
3. Press [key:photo.pick] to pick a photo you want to keep and [key:photo.reject] to reject one. Give stars with [key:photo.stars.1] to [key:photo.stars.5].
4. Press **Similar shots** in the sidebar to find series of almost the same photo, and [key:view.compare] to compare them side by side.
5. Press **Export** at the top right. CullSnap copies what you picked to a new folder.

Your photos stay as they are. CullSnap never changes a photo, and it moves files only after you confirm it. Marks are saved at once, so you can stop at any time and go on later.

Made a mistake? [key:edit.undo] takes back the last step. See [page:undo].
`,
        sources: ['welcome/Welcome.tsx'],
    },
    {
        id: 'window',
        group: 'Start',
        title: 'The window',
        summary: 'What the parts of the window are for, and how to make room for photos.',
        words: 'sidebar toolbar panels layout inspector status line hide resize theme',
        text: `
## The parts
- **Left, the sidebar:** your recent folders under **Sources**, and the photos of the open one under **This shoot**: **All**, **Picked**, **Unreviewed**, **Rejected** and **Similar shots**.
- **Top:** the view (**Grid**, **Cull**, **People**), filters, order and export.
- **Right, the inspector:** **Info** about the photo, its **People**, and **Activity** with what runs in the background.
- **Bottom:** how many photos there are and what CullSnap is working on.

## Make room
- [key:view.panels] hides both side panels, and shows them again.
- Drag the line between two parts to change their width.
- [key:view.sidebar] shows or hides only the sidebar, [key:view.inspector] only the inspector.

## Dark or light
Choose it under [setting:theme]. The colour behind a large photo has its own setting, [setting:canvas]. A right click on the large photo also offers it.
`,
        commands: ['view.inspector', 'view.panels', 'view.sidebar', 'app.close', 'app.minimise'],
        settings: ['theme', 'canvas'],
        methods: ['SaveTheme', 'GetTheme', 'GetLayout', 'SaveLayout', 'OpenFolderInFinder'],
        sources: ['App.tsx', 'shell/PaneDivider.tsx', 'shell/Shell.tsx', 'shell/SourceList.tsx', 'shell/Toolbar.tsx', 'theme.ts', 'loupe/canvas.ts'],
    },
    {
        id: 'commands',
        group: 'Start',
        title: 'Keys and the command box',
        summary: 'Every key in one list, and one box that finds everything.',
        words: 'shortcuts keyboard hotkeys search palette find',
        text: `
## The command box
Press [key:app.commands] and type a few letters. The box finds commands, settings, people, recent folders, photos by file name, and pages of this guide. Press Enter to start the one that is marked.

## The list of keys
Press [key:app.shortcuts] for all keys with a filter. Each page of this guide also shows the keys that belong to it.

## Keys that work everywhere
[key:app.guide] opens this guide at the page for what is on the screen. On a Mac laptop, F1 may need the Fn key.
`,
        commands: ['app.commands', 'app.shortcuts', 'app.guide'],
        methods: ['ShouldShowKeysHint', 'CloseKeysHint'],
        sources: ['command-box/', 'welcome/KeysHint.tsx'],
    },
];
