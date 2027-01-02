// Keeps the guide in the app (src/guide) up to date with what CullSnap can do.
// "npm run build" runs it, so that neither CI nor a release builds an app with a
// guide that has fallen behind.
//
//   npm run guide:check      fail if the guide misses something or may be out of date
//   npm run guide:reviewed   record the visible words as they are now, after the
//                            pages that it names were read and corrected
//
// It fails when
//   - a command, a setting, a method of the backend or a file with visible words
//     is on no page (src/guide/notExplained.ts holds what is left out, and why);
//   - a page names a button, a key, a setting, a page or a file that is not there;
//   - the visible words of a feature changed since its pages were last looked at.
// It can't tell whether a page is right or well written. That takes a reader.
import { existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';
import { COMMANDS } from '../src/commands.ts';
import { FILES_LEFT_OUT, METHODS_LEFT_OUT, SETTINGS_LEFT_OUT } from '../src/guide/notExplained.ts';
import { GROUPS, type Page } from '../src/guide/page.ts';
import { PAGES } from '../src/guide/pages.ts';
import { covers, linesOf } from '../src/guide/text.ts';
import { SECTIONS, SETTINGS, type Setting } from '../src/settings/settings.ts';

const root = new URL('../', import.meta.url);
const recordFile = new URL('src/guide/reviewed.json', root);
const read = (path: string) => readFileSync(new URL(path, root), 'utf8').replace(/\r\n/g, '\n');

/** The visible words of each file of src, command and setting, by name. */
export type Words = Record<string, readonly string[]>;

/** What CullSnap has, for the pages to be compared with. */
export interface Facts {
    commands: readonly { id: string; title: string }[];
    settings: readonly Setting[];
    /** The exported methods of App, which Wails writes into wailsjs. */
    methods: readonly string[];
    /** By path below src. */
    files: Words;
    /** The pages that screens open with data-guide or guide. */
    opened: readonly string[];
}

const LOGS = /^(console\.\w+|reportError|logger\.\w+)$/;
const SELECTS = /\.(querySelector|querySelectorAll|closest|matches)$/;
// Attributes that hold no words for the person.
const SILENT = new Set(['className', 'style', 'key', 'id', 'name', 'type', 'kind', 'size', 'role', 'guide', 'data-guide', 'rel', 'target']);

/** The words that a source file shows: the text in JSX, and strings that read like a name or a sentence. */
export function visibleWords(path: string, source: string, opened: string[] = []): string[] {
    const file = ts.createSourceFile(path, source, ts.ScriptTarget.Latest, true, path.endsWith('x') ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
    const words = new Set<string>();
    const add = (text: string) => {
        const line = text.replace(/\s+/g, ' ').trim();
        if (/\p{L}{2}/u.test(line)) words.add(line);
    };
    const visit = (node: ts.Node): void => {
        if (ts.isImportDeclaration(node) || ts.isTypeNode(node)) return;
        if (ts.isCallExpression(node)) {
            const called = node.expression.getText(file);
            if (LOGS.test(called) || SELECTS.test(called)) return;
        }
        if (ts.isJsxAttribute(node)) {
            const name = node.name.getText(file);
            if (/^(data-)?guide$/.test(name) && node.initializer && ts.isStringLiteral(node.initializer)) opened.push(node.initializer.text);
            if (SILENT.has(name)) return;
        }
        if (ts.isJsxText(node)) add(node.text);
        else if (ts.isStringLiteralLike(node) || ts.isTemplateHead(node) || ts.isTemplateMiddleOrTemplateTail(node)) {
            if (/^\p{Lu}/u.test(node.text) || /\p{L}+\s+\p{L}/u.test(node.text)) add(node.text);
        }
        ts.forEachChild(node, visit);
    };
    visit(file);
    return [...words].sort();
}

/** Reads what CullSnap has from its source. */
export function readFacts(): Facts {
    const opened = SECTIONS.map(section => section.guide);
    const files: Words = {};
    for (const entry of readdirSync(new URL('src/', root), { recursive: true }) as string[]) {
        const path = entry.replaceAll('\\', '/');
        if (!/\.tsx?$/.test(path) || /\.(test|testing)\.tsx?$|\.d\.ts$/.test(path)) continue;
        const words = visibleWords(path, read(`src/${path}`), opened);
        if (words.length > 0) files[path] = words;
    }
    return {
        commands: COMMANDS,
        settings: SETTINGS,
        methods: [...read('wailsjs/go/app/App.d.ts').matchAll(/^export function (\w+)\(/gm)].map(m => m[1]),
        files,
        opened,
    };
}

// The frame around every feature. A page may name what it shows without listing
// it as a source, or each change there would ask for most pages to be read.
const FRAME = ['App.tsx', 'shell/'];

const isIn = (path: string, sources: readonly string[] | undefined) =>
    !!sources?.some(source => (source.endsWith('/') ? path.startsWith(source) : path === source));

// Without what a name is filled up with: dots for a dialog, a bracket for a number.
const bare = (name: string) => name.replace(/[\s.…:,(]+$/, '');

/** The words that have to be looked at again when they change: of files, commands and settings. */
export function wordsOf(facts: Facts): Words {
    const left = Object.values(FILES_LEFT_OUT).flat();
    const words: Record<string, readonly string[]> = {};
    for (const [path, list] of Object.entries(facts.files)) if (!isIn(path, left)) words[path] = list;
    for (const command of facts.commands) words[`command ${command.id}`] = [command.title];
    const settingsLeft = Object.values(SETTINGS_LEFT_OUT).flat();
    for (const setting of facts.settings) {
        if (!settingsLeft.includes(setting.id)) words[`setting ${setting.id}`] = [setting.title, ...(setting.help ? [setting.help] : [])];
    }
    return words;
}

/** The pages that explain a file, command or setting of wordsOf. */
function pagesFor(name: string, pages: readonly Page[]): Page[] {
    const [kind, id] = name.split(' ');
    return pages.filter(page => (kind === 'command' ? covers(page.commands, id)
        : kind === 'setting' ? !!page.settings?.includes(id) : isIn(name, page.sources)));
}

/** Everything that the guide misses, or that it says of something that is not there. */
export function gaps(facts: Facts, pages: readonly Page[]): string[] {
    const problems: string[] = [];
    const ids = pages.map(page => page.id);
    const methodsLeft = Object.values(METHODS_LEFT_OUT).flat();
    const filesLeft = Object.values(FILES_LEFT_OUT).flat();

    for (const command of facts.commands) {
        if (!pages.some(page => covers(page.commands, command.id))) problems.push(`The command "${command.title}" (${command.id}) is on no page.`);
    }
    const settingsLeft = Object.values(SETTINGS_LEFT_OUT).flat();
    for (const setting of facts.settings) {
        const on = pages.some(page => page.settings?.includes(setting.id));
        const left = settingsLeft.includes(setting.id);
        if (!on && !left) problems.push(`The setting "${setting.title}" (${setting.id}) is on no page.`);
        if (on && left) problems.push(`The setting ${setting.id} is on a page and in notExplained.ts.`);
    }
    for (const method of facts.methods) {
        const on = pages.some(page => page.methods?.includes(method));
        if (!on && !methodsLeft.includes(method)) problems.push(`The method App.${method} is on no page. Which feature is it part of?`);
        if (on && methodsLeft.includes(method)) problems.push(`The method App.${method} is on a page and in notExplained.ts.`);
    }
    for (const path of Object.keys(facts.files)) {
        const on = pages.some(page => isIn(path, page.sources));
        if (!on && !isIn(path, filesLeft)) problems.push(`src/${path} shows words and is on no page.`);
        if (on && isIn(path, filesLeft)) problems.push(`src/${path} is on a page and in notExplained.ts.`);
    }
    for (const method of methodsLeft) if (!facts.methods.includes(method)) problems.push(`notExplained.ts names App.${method}, which is not there.`);
    for (const source of filesLeft) {
        if (!Object.keys(facts.files).some(path => isIn(path, [source]))) problems.push(`notExplained.ts names src/${source}, which shows no words.`);
    }
    for (const id of facts.opened) if (!ids.includes(id)) problems.push(`A screen opens the page "${id}", which is not there.`);

    for (const page of pages) {
        const wrong = (what: string) => problems.push(`Page "${page.id}": ${what}`);
        if (ids.indexOf(page.id) !== pages.indexOf(page)) wrong('a second page has this id.');
        if (!GROUPS.includes(page.group)) wrong(`there is no group "${page.group}".`);
        for (const id of page.commands ?? []) if (!facts.commands.some(c => covers([id], c.id))) wrong(`there is no command "${id}".`);
        for (const id of page.settings ?? []) if (!facts.settings.some(s => s.id === id)) wrong(`there is no setting "${id}".`);
        for (const id of page.methods ?? []) if (!facts.methods.includes(id)) wrong(`there is no method App.${id}.`);
        for (const source of page.sources ?? []) {
            if (!Object.keys(facts.files).some(path => isIn(path, [source]))) wrong(`src/${source} shows no words, or is not there.`);
        }
        const names = new Set([
            ...Object.entries(facts.files).filter(([path]) => isIn(path, [...FRAME, ...page.sources ?? []])).flatMap(([, words]) => words),
            ...facts.commands.map(c => c.title), ...facts.settings.map(s => s.title),
        ].map(bare));
        for (const part of linesOf(page.text).flat()) {
            if (part.kind === 'name') {
                // "**Top:**" is a heading within the line, not a name on the screen.
                if (!/[:.]$/.test(part.text) && !names.has(bare(part.text))) wrong(`no screen of its sources shows "${part.text}".`);
            } else if (part.kind === 'key') {
                if (!facts.commands.some(c => c.id === part.id)) wrong(`there is no command "${part.id}".`);
            } else if (part.kind === 'setting') {
                if (!facts.settings.some(s => s.id === part.id)) wrong(`there is no setting "${part.id}".`);
            } else if (part.kind === 'page' && !ids.includes(part.id)) wrong(`there is no page "${part.id}".`);
        }
    }
    return problems;
}

/** What changed on screen since the pages were last looked at. */
export function changes(now: Words, reviewed: Words, pages: readonly Page[]): string[] {
    const found: string[] = [];
    for (const name of [...new Set([...Object.keys(now), ...Object.keys(reviewed)])].sort()) {
        const before = reviewed[name] ?? [];
        const after = now[name] ?? [];
        const lines = [...after.filter(w => !before.includes(w)).map(w => `    + ${w}`), ...before.filter(w => !after.includes(w)).map(w => `    - ${w}`)];
        if (lines.length === 0) continue;
        const look = pagesFor(name, pages).map(page => page.id).join(', ') || (name in now ? 'none yet' : 'none, it is gone');
        found.push([`${name} (pages: ${look})`, ...lines].join('\n'));
    }
    return found;
}

function main() {
    const facts = readFacts();
    const words = wordsOf(facts);
    const reviewed: Words = existsSync(recordFile) ? JSON.parse(readFileSync(recordFile, 'utf8')) : {};
    const missing = gaps(facts, PAGES);
    const changed = changes(words, reviewed, PAGES);
    if (missing.length > 0) console.error(`The guide (src/guide/pages) is not complete:\n  ${missing.join('\n  ')}\n`);
    if (process.argv.includes('--reviewed')) {
        console.log(changed.length > 0 ? `Recorded as looked at:\n${changed.join('\n')}` : 'No visible words changed.');
        writeFileSync(recordFile, `${JSON.stringify(Object.fromEntries(Object.entries(words).sort(([a], [b]) => (a < b ? -1 : 1))), null, 1)}\n`);
    } else if (changed.length > 0) {
        console.error(`What the window says has changed. Read these pages of the guide, correct them if needed, and run "npm run guide:reviewed":\n${changed.join('\n')}`);
    }
    if (missing.length > 0 || (changed.length > 0 && !process.argv.includes('--reviewed'))) process.exit(1);
    console.log(`The guide covers all ${facts.commands.length} commands, ${facts.settings.length} settings and ${facts.methods.length} methods.`);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) main();
