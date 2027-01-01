// Reads the text of a page: "## " starts a heading, "1. " and "- " a list, and
// everything else is a paragraph. Pure, and read by Node, see page.ts.

export type Inline =
    | { kind: 'text' | 'name'; text: string }
    | { kind: 'key' | 'setting' | 'page'; id: string };

export type Block =
    | { kind: 'heading' | 'paragraph'; parts: Inline[] }
    | { kind: 'steps' | 'points'; items: Inline[][] };

const MARKS = /\*\*([^*]+)\*\*|\[(key|setting|page):([^\]]+)\]/g;

function inline(line: string): Inline[] {
    const parts: Inline[] = [];
    let at = 0;
    for (const found of line.matchAll(MARKS)) {
        if (found.index > at) parts.push({ kind: 'text', text: line.slice(at, found.index) });
        parts.push(found[1] !== undefined ? { kind: 'name', text: found[1] }
            : { kind: found[2] as 'key' | 'setting' | 'page', id: found[3] });
        at = found.index + found[0].length;
    }
    if (at < line.length) parts.push({ kind: 'text', text: line.slice(at) });
    return parts;
}

/** The blocks of a page's text. A paragraph, a point and a step are one line each. */
export function blocksOf(text: string): Block[] {
    const blocks: Block[] = [];
    const item = (kind: 'steps' | 'points', line: string) => {
        const last = blocks.at(-1);
        if (last?.kind === kind) last.items.push(inline(line));
        else blocks.push({ kind, items: [inline(line)] });
    };
    for (const line of text.split('\n').map(l => l.trim()).filter(Boolean)) {
        const step = /^\d+\. (.*)$/.exec(line);
        if (step) item('steps', step[1]);
        else if (line.startsWith('- ')) item('points', line.slice(2));
        else if (line.startsWith('## ')) blocks.push({ kind: 'heading', parts: inline(line.slice(3)) });
        else blocks.push({ kind: 'paragraph', parts: inline(line) });
    }
    return blocks;
}

/** Each line of a page's text as its parts, whatever block it is in. */
export const linesOf = (text: string): Inline[][] =>
    blocksOf(text).flatMap(block => ('items' in block ? block.items : [block.parts]));

/** Whether a list of command ids, where "a.*" stands for all that start with "a.", has this one. */
export const covers = (ids: readonly string[] | undefined, id: string): boolean =>
    !!ids?.some(known => known === id || (known.endsWith('.*') && id.startsWith(known.slice(0, -1))));
