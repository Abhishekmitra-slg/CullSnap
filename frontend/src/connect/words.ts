// The words of Settings for the person's own programs.

export const PROGRAMS = [
    {value: 'claude-code', label: 'Claude Code'},
    {value: 'codex', label: 'Codex'},
    {value: 'gemini', label: 'Gemini CLI'},
    {value: 'copilot', label: 'Copilot CLI'},
    {value: 'claude-desktop', label: 'Claude Desktop'},
    {value: 'cursor', label: 'Cursor'},
    {value: 'vscode', label: 'VS Code'},
    {value: 'script', label: 'A script or another program'},
] as const;

export type ProgramKind = (typeof PROGRAMS)[number]['value'];

/** The name a program gets unless the person types one. */
export function defaultName(value: ProgramKind): string {
    return value === 'script' ? 'Script' : programLabel(value);
}

export function programLabel(value: string): string {
    return PROGRAMS.find(p => p.value === value)?.label ?? value;
}

interface Step {
    group: string;
    title: string;
    help: string;
    /** What "ask" says, where "Asks me each time" would not say enough. */
    ask?: string;
}

export const PARTS: readonly {title: string; steps: readonly Step[]}[] = [
    {title: 'Can see', steps: [
        {group: 'lists', title: 'Lists and scores', help: 'File names, paths, marks, ratings, scores and groups of similar shots.'},
        {group: 'photos', title: 'Photos', help: 'The pictures themselves, as smaller copies.'},
        {group: 'faces', title: 'Faces', help: 'Close-ups of faces and which photos show the same person, without names.'},
    ]},
    {title: 'Can change in CullSnap', steps: [
        {group: 'analysis', title: 'Analysis on this computer', help: 'Start the analysis and the search for similar shots.'},
        {group: 'marks', title: 'Marks and ratings', help: 'Pick, reject and rate photos.', ask: 'Suggests, I review'},
        {group: 'people', title: 'People', help: 'Name and merge people.'},
        {group: 'settings', title: 'Settings and installs', help: 'Change settings of CullSnap and install what it needs.'},
    ]},
    {title: 'Can change on disk, bring in or spend', steps: [
        {group: 'move', title: 'Move aside', help: 'Move rejected or similar photos into a folder beside them. Every move can be undone.'},
        {group: 'export', title: 'Export', help: 'Copy photos to another folder.'},
        {group: 'open', title: 'The folder that is shown', help: 'Show another folder in CullSnap.'},
        {group: 'bring', title: 'Bring photos in', help: 'Import from cameras, cards and cloud albums.'},
        {group: 'paid', title: 'Paid analysis', help: 'Send photos to your AI provider, which bills you.'},
    ]},
];

export const OFF = 'Off';
export const ASK = 'Asks me each time';
export const ALLOW = 'Allowed';

/** The folder choices. */
export const SHOWN = 'The folder that CullSnap shows';
export const OPENED = 'Every folder I have opened, and any I open later';
export const PICKED = 'Only folders I choose';

export const INTRO = 'Your own programs and scripts working on CullSnap from outside. You choose what each may see and do. '
    + 'What one looks at goes wherever it sends it; CullSnap can’t see that.';

/** "Last used 2 Jan", from the time the backend gives. */
export function used(lastUsed: string, paused: boolean): string {
    if (paused) return 'Paused';
    if (!lastUsed) return 'Not used yet';
    return `Last used ${new Date(lastUsed).toLocaleDateString(undefined, {day: 'numeric', month: 'short'})}`;
}

const SEEN: Record<string, string> = {lists: 'lists', photos: 'photos', faces: 'faces'};

function joined(words: string[]): string {
    return words.length < 2 ? words.join('') : `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`;
}

/** One sentence that says what the rows add up to. */
export function summary(name: string, rows: readonly {group: string; value: string}[]): string {
    const seen = rows.filter(r => SEEN[r.group] && r.value !== 'off').map(r => SEEN[r.group]);
    const parts = [seen.length ? `can see your ${joined(seen)}` : 'can’t see your photos or lists'];
    if (rows.some(r => r.group === 'marks' && r.value !== 'off')) parts.push('suggests marks');
    if (rows.some(r => r.group === 'analysis' && r.value !== 'off')) parts.push('may start the analysis');
    const rest = rows.filter(r => !SEEN[r.group] && r.group !== 'marks' && r.group !== 'analysis');
    const asking = rest.filter(r => r.value !== 'off').length;
    if (asking === 0) parts.push('can do nothing else');
    else parts.push(asking === rest.length ? 'asks before anything else' : 'asks before the other steps that are on');
    return `${name} ${joined(parts)}.`;
}
