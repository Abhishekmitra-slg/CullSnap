import type { ShortcutActions } from './hooks/useShortcuts';

/** What the command box and the shortcut sheet put together. */
export type CommandGroup = 'Photo' | 'View' | 'Go' | 'Shoot' | 'App';

/** What a command acts on. */
export type Need = 'folder' | 'photo' | 'undo' | 'redo';

/**
 * One thing the person can do. The key handler, the zoom keys, the table in the
 * README and later the shortcut sheet and command box are all made from this
 * list, so that they can't disagree.
 */
export interface Command {
    id: string;
    title: string;
    group: CommandGroup;
    /**
     * Keys as "p", "shift+x", "mod+a" or "arrowleft": mod is Command on a Mac
     * and Control elsewhere. They are compared without case.
     */
    keys?: readonly string[];
    /** More words that find it in a search. */
    words?: readonly string[];
    /** Whether holding the key runs it again. Never for a mark: each can move on to a photo nobody has seen. */
    repeats?: boolean;
    /**
     * The keys of its entry in the application menu (main.go), which owns them:
     * the page must not listen for these.
     */
    menuKeys?: readonly string[];
    /** Only while the photo is zoomed, or only where zoom can be used. useZoom runs these. */
    zoom?: 'zoomed' | 'zoomable';
    /** What there has to be for it to do anything. Without it, it always can. */
    needs?: Need;
    /** Works on the settings and the people view too, which take every photo key. */
    overPages?: boolean;
    /** Works from a text box too. On a Mac only with Command there: Control edits the text. */
    fromText?: boolean;
    /** Works while a dialog is open too. */
    overDialogs?: boolean;
    run?: (actions: ShortcutActions) => void;
}

const history: readonly Command[] = [
    { id: 'edit.undo', title: 'Undo', group: 'Photo', keys: ['mod+z'], words: ['back', 'take back'], needs: 'undo', run: a => a.undo() },
    { id: 'edit.redo', title: 'Redo', group: 'Photo', keys: ['mod+shift+z', 'mod+y'], words: ['again'], needs: 'redo', run: a => a.redo() },
];

const stars = [1, 2, 3, 4, 5].flatMap((n): Command[] => [
    {
        id: `photo.stars.${n}`, needs: 'photo', title: n === 1 ? '1 star' : `${n} stars`, group: 'Photo', keys: [`${n}`],
        words: ['rate', 'rating'], run: a => a.rate(n),
    },
    {
        id: `photo.stars.${n}.next`, needs: 'photo', title: n === 1 ? '1 star and move on' : `${n} stars and move on`, group: 'Photo',
        keys: [`shift+${n}`], words: ['rate', 'rating', 'next'], run: a => a.rateAndNext(n),
    },
]);

const arrows = [['left', 'Left'], ['right', 'Right'], ['up', 'Up'], ['down', 'Down']] as const;

const moves = arrows.flatMap(([way, key]): Command[] => [
    {
        id: `go.${way}`, title: `Move ${way}`, group: 'Go', keys: [`arrow${way}`], repeats: true,
        run: a => a.move(`Arrow${key}`),
    },
    {
        id: `go.extend.${way}`, title: `Select ${way}wards`, group: 'Go', keys: [`shift+arrow${way}`], repeats: true,
        run: a => a.extend(`Arrow${key}`),
    },
    {
        id: `view.pan.${way}`, title: `Move the zoomed photo ${way}`, group: 'View', keys: [`shift+arrow${way}`],
        repeats: true, zoom: 'zoomed',
    },
]);

/** Every command, in the order a list shows them. */
export const COMMANDS: readonly Command[] = [
    { id: 'photo.pick', needs: 'photo', title: 'Pick', group: 'Photo', keys: ['p', 's'], words: ['select', 'keep'], run: a => a.togglePick() },
    { id: 'photo.reject', needs: 'photo', title: 'Reject', group: 'Photo', keys: ['x'], run: a => a.reject() },
    { id: 'photo.unflag', needs: 'photo', title: 'Take pick and reject away', group: 'Photo', keys: ['u'], words: ['unflag', 'unpick'], run: a => a.unflag() },
    { id: 'photo.pick.next', needs: 'photo', title: 'Pick and move on', group: 'Photo', keys: ['shift+p', 'shift+s'], run: a => a.pickAndNext() },
    { id: 'photo.reject.next', needs: 'photo', title: 'Reject and move on', group: 'Photo', keys: ['shift+x'], run: a => a.rejectAndNext() },
    ...stars,
    { id: 'photo.stars.0', needs: 'photo', title: 'Clear stars', group: 'Photo', keys: ['0'], words: ['rating'], run: a => a.clearRating() },
    ...history,

    ...moves,
    { id: 'go.open', needs: 'photo', title: 'Look at the photo large', group: 'Go', keys: ['enter'], run: a => a.open() },
    { id: 'go.back', title: 'Back', group: 'Go', keys: ['escape'], run: a => a.back() },
    { id: 'go.select.all', needs: 'photo', title: 'Select all photos', group: 'Go', keys: ['mod+a'], run: a => a.selectAll() },
    { id: 'go.select.one', needs: 'photo', title: 'Select only the current photo', group: 'Go', keys: ['mod+d'], run: a => a.collapseSelection() },

    { id: 'view.grid', needs: 'folder', title: 'Grid', group: 'View', keys: ['g'], run: a => a.showGrid() },
    { id: 'view.compare', needs: 'photo', title: 'Compare photos side by side', group: 'View', keys: ['c'], words: ['similar', 'best'], run: a => a.compare() },
    // In Compare, while similar shots are reviewed there. Compare acts on them itself.
    { id: 'compare.keep', title: 'Keep this similar shot, or not', group: 'View', keys: ['k'] },
    { id: 'compare.next', title: 'Next group of similar shots', group: 'View', keys: ['n'] },
    { id: 'compare.previous', title: 'Previous group of similar shots', group: 'View', keys: ['shift+n'] },
    { id: 'view.cull', needs: 'folder', title: 'One large photo', group: 'View', keys: ['e'], words: ['cull', 'loupe'], run: a => a.showCull() },
    { id: 'view.inspector', title: 'Show or hide the inspector', group: 'View', keys: ['i', 'a'], menuKeys: ['mod+i'], run: a => a.toggleAIPanel() },
    { id: 'view.panels', title: 'Show or hide both side panels', group: 'View', keys: ['h'], run: a => a.togglePanels() },
    { id: 'view.cells.larger', needs: 'folder', title: 'Larger photos in the grid', group: 'View', keys: ['mod+=', 'mod++'], repeats: true, run: a => a.resizeCells(1) },
    { id: 'view.cells.smaller', needs: 'folder', title: 'Smaller photos in the grid', group: 'View', keys: ['mod+-'], repeats: true, run: a => a.resizeCells(-1) },
    { id: 'view.zoom', title: 'Zoom to 100% or fit', group: 'View', keys: ['z'], zoom: 'zoomable' },
    { id: 'view.face', title: 'Zoom to the next face', group: 'View', keys: ['f'], zoom: 'zoomable' },
    { id: 'view.zoom.end', title: 'End zoom', group: 'View', keys: ['escape'], zoom: 'zoomed' },
    { id: 'view.sidebar', title: 'Show or hide the sidebar', group: 'View', menuKeys: ['mod+b'] },

    { id: 'shoot.open', title: 'Open a folder', group: 'Shoot', menuKeys: ['mod+o'] },

    { id: 'app.commands', title: 'Command box', group: 'App', keys: ['mod+k'], overPages: true, fromText: true, run: a => a.openCommandBox() },
    { id: 'app.shortcuts', title: 'Keyboard shortcuts', group: 'App', keys: ['?'], overPages: true, words: ['keys', 'help'], run: a => a.openShortcuts() },
    { id: 'app.guide', title: 'Guide', group: 'App', keys: ['f1'], menuKeys: ['mod+/'], overPages: true, fromText: true, overDialogs: true, words: ['help', 'manual', 'how to'], run: a => a.openGuide() },
    { id: 'app.settings', title: 'Settings', group: 'App', menuKeys: ['mod+,'] },
    { id: 'app.close', title: 'Close CullSnap', group: 'App', menuKeys: ['mod+w'] },
    { id: 'app.minimise', title: 'Minimise the window', group: 'App', menuKeys: ['mod+m'] },
];

/** The parts of a key event that decide which command it means. */
export type KeyPress = Pick<KeyboardEvent, 'key' | 'code' | 'shiftKey' | 'metaKey' | 'ctrlKey' | 'altKey'>;

/**
 * The names a press can have in the list, the more exact one first: Shift with
 * a key that has no command of its own means the key alone.
 */
export function chordsOf(e: KeyPress): string[] {
    const key = e.key.toLowerCase();
    if (e.metaKey || e.ctrlKey || e.altKey) {
        if (!(e.metaKey || e.ctrlKey) || e.altKey) return [];
        return e.shiftKey ? [`mod+shift+${key}`, `mod+${key}`] : [`mod+${key}`];
    }
    if (!e.shiftKey) return [key];
    // With Shift a digit key types a sign that depends on the keyboard. Where it
    // types the digit itself, as on a French one, Shift is how to rate.
    if (/^[0-9]$/.test(e.key)) return [key];
    const star = /^Digit([1-5])$/.exec(e.code)?.[1];
    return star ? [`shift+${star}`] : [`shift+${key}`, key];
}

/** The command of a press among those that the given filter lets through, or undefined. */
export function commandFor(e: KeyPress, among: (command: Command) => boolean): Command | undefined {
    for (const chord of chordsOf(e)) {
        const command = COMMANDS.find(c => among(c) && c.keys?.includes(chord));
        if (command) return command;
    }
    return undefined;
}

/**
 * Whether a press is to run its command: a held key does so only where that is
 * wanted. The key stays the command's all the same, so that the web view does
 * not act on it.
 */
export const runsOn = (command: Command, e: { repeat: boolean }) => !e.repeat || !!command.repeats;

const ROWS: readonly [string, readonly string[]][] = [
    ['Pick, or take the pick away', ['photo.pick']],
    ['Reject', ['photo.reject']],
    ['Take pick and reject away', ['photo.unflag']],
    ['1 to 5 stars (the same again clears them)', [1, 2, 3, 4, 5].map(n => `photo.stars.${n}`)],
    ['Clear stars', ['photo.stars.0']],
    ['Mark and move on', ['photo.pick.next', 'photo.reject.next', ...[1, 2, 3, 4, 5].map(n => `photo.stars.${n}.next`)]],
    ['Move', moves.filter(c => c.id.startsWith('go.') && !c.id.includes('extend')).map(c => c.id)],
    ['Select on the way', moves.filter(c => c.id.startsWith('go.extend')).map(c => c.id)],
    ['Select all, or only the current photo', ['go.select.all', 'go.select.one']],
    ['Grid, or one large photo', ['view.grid', 'view.cull']],
    ['Compare side by side (there Enter picks one and rejects the others that have no mark yet)', ['view.compare']],
    ['Similar shots: keep or not, next group, previous group', ['compare.keep', 'compare.next', 'compare.previous']],
    ['Look at the photo large, and back', ['go.open', 'go.back']],
    ['Larger or smaller photos in the grid', ['view.cells.larger', 'view.cells.smaller']],
    ['Zoom to 100% or fit', ['view.zoom']],
    ['Zoom to the next face', ['view.face']],
    ['Move around a zoomed photo', moves.filter(c => c.zoom).map(c => c.id)],
    ['Undo, redo', ['edit.undo', 'edit.redo']],
    ['Inspector', ['view.inspector']],
    ['Both side panels', ['view.panels']],
    ['Sidebar', ['view.sidebar']],
    ['Open a folder', ['shoot.open']],
    ['Command box', ['app.commands']],
    ['This list of keys', ['app.shortcuts']],
    ['The guide, at the page for what is on the screen', ['app.guide']],
    ['Settings', ['app.settings']],
];

/** One line of a table of keys, where five stars are one line. */
export interface KeyRow {
    what: string;
    group: CommandGroup;
    keys: string[];
    /** The commands that the keys run. */
    commands: readonly string[];
}

/** The table of keys for the README, the shortcut sheet and Help. */
export function keyRows(): KeyRow[] {
    return ROWS.map(([what, ids]) => {
        const commands = ids.flatMap(id => COMMANDS.filter(c => c.id === id));
        // The second way to write the plus key is the same key to the person.
        const keys = commands.flatMap(c => [...c.keys ?? [], ...c.menuKeys ?? []]);
        return { what, group: commands[0].group, keys: keys.filter(k => k !== 'mod++'), commands: ids };
    });
}

const WRITTEN: Record<string, string> = {
    mod: 'Ctrl/⌘', shift: 'Shift', enter: 'Enter', escape: 'Esc',
    arrowleft: '←', arrowright: '→', arrowup: '↑', arrowdown: '↓',
};

const written = (chord: string) => {
    // "mod++" is the plus key itself.
    const parts = chord.endsWith('++') ? [...chord.slice(0, -2).split('+'), '+'] : chord.split('+');
    return `\`${parts.map(p => WRITTEN[p] ?? p.toUpperCase()).join('+')}\``;
};

/** The table of keys as the README holds it. A test keeps the two the same. */
export function readmeTable(): string {
    const rows = keyRows().map(({ what, keys }) => `| ${keys.map(written).join(' ')} | ${what} |`);
    return ['| Keys | What they do |', '|---|---|', ...rows].join('\n');
}
