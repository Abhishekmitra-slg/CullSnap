// Finds pages of the guide. Pure.
import { COMMANDS, type Command } from '../commands';
import { match, prepare } from '../command-box/match';
import { shortcutLabel } from '../platform';
import { SETTINGS, type Setting } from '../settings/settings';
import type { Page } from './page';
import { PAGES } from './pages';
import { covers, linesOf, type Inline } from './text';

export const pageOf = (id: string): Page | undefined => PAGES.find(page => page.id === id);
export const commandOf = (id: string): Command | undefined => COMMANDS.find(command => command.id === id);
export const settingOf = (id: string): Setting | undefined =>
    (SETTINGS as readonly Setting[]).find(setting => setting.id === id);

/** The key that a page names for a command: the first one it has. */
export const keyOf = (command: Command): string => (command.keys ?? command.menuKeys ?? [''])[0];

/** A line of a page in plain words, as it is read on screen. */
export function plain(parts: readonly Inline[]): string {
    return parts.map(part => {
        switch (part.kind) {
        case 'key': {
            const command = commandOf(part.id);
            return command ? shortcutLabel(keyOf(command)) : '';
        }
        case 'setting': return settingOf(part.id)?.title ?? '';
        case 'page': return pageOf(part.id)?.title ?? '';
        default: return part.text;
        }
    }).join('');
}

export interface Hit {
    page: Page;
    /** The line of the page that the words are in, or what the page is for. */
    line: string;
}

interface Entry {
    label: string;
    words: string;
    hit: Hit;
}

/** The sentences of a line, so that a hit shows the one that matters and not a whole paragraph. */
const sentencesOf = (line: string): string[] => line.replace(/([.!?]) /g, '$1\n').split('\n');

/** Each place that words can be found in: the page as a whole, and each of its sentences. */
function entriesOf(page: Page): { titles: Entry[]; words: Entry[]; lines: Entry[] } {
    const commands = COMMANDS.filter(command => covers(page.commands, command.id));
    const keys = commands.map(c => `${c.title} ${[...c.keys ?? [], ...c.menuKeys ?? []].map(shortcutLabel).join(' ')}`);
    const settings = (page.settings ?? []).flatMap(id => settingOf(id) ?? []);
    const entry = (line: string, words = ''): Entry => ({ label: line, words: `${page.title} ${words}`, hit: { page, line } });
    return {
        titles: [{ label: page.title, words: '', hit: { page, line: page.summary } }],
        words: [{ label: page.words ?? '', words: page.title, hit: { page, line: page.summary } }],
        lines: [
            entry(page.summary),
            ...linesOf(page.text).flatMap(parts => sentencesOf(plain(parts))).map(sentence => entry(sentence)),
            ...settings.map(setting => entry(setting.title, `${setting.help ?? ''} ${setting.words ?? ''}`)),
            ...keys.map(line => entry(line)),
            // Words spread over the page still find it.
            entry(page.summary, [page.words, ...linesOf(page.text).map(plain), ...keys, ...settings.map(s => s.title)].join(' ')),
        ],
    };
}

/** The pages that hold every typed word, those about it first, each with the line that has it. */
export function searchGuide(query: string): Hit[] {
    const all = PAGES.map(entriesOf);
    const find = (entries: Entry[]) => match(prepare(entries), query, entries.length).map(entry => entry.hit);
    const titles = find(all.flatMap(e => e.titles));
    const lines = find(all.flatMap(e => e.lines));
    // A page found by its search words alone still shows the line that has them, if it has one.
    const words = find(all.flatMap(e => e.words)).map(hit => lines.find(({ page }) => page === hit.page) ?? hit);
    const seen = new Set<string>();
    return [...titles, ...words, ...lines].filter(({ page }) => !seen.has(page.id) && seen.add(page.id));
}
