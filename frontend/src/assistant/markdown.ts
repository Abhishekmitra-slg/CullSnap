// A small reader of the Markdown that assistants write: paragraphs, headings,
// lists, code, tables, bold, italics and links. It makes a tree that
// Markdown.tsx draws as React elements, so nothing of the text is ever HTML.
// The text is another program's and may be hostile: everything is bounded.

export type Inline =
    | {kind: 'text'; text: string}
    | {kind: 'code'; text: string}
    | {kind: 'bold' | 'italic'; children: Inline[]}
    /** address is the whole address as the browser will read it. */
    | {kind: 'link'; children: Inline[]; address: string};

export type Block =
    | {kind: 'paragraph' | 'heading'; children: Inline[]}
    | {kind: 'list'; ordered: boolean; start: number; items: {indent: number; children: Inline[]}[]}
    | {kind: 'code'; text: string}
    | {kind: 'table'; head: Inline[][]; rows: Inline[][][]};

const MAX_DEPTH = 4;
const MAX_COLUMNS = 12;

// Control characters other than tab and newline, and characters that are not
// seen but change how text is read: soft hyphen, zero width, direction marks and
// overrides, and the invisible "tag" letters.
const INVISIBLE = new RegExp(
    '[\\u0000-\\u0008\\u000B-\\u001F\\u007F-\\u009F\\u00AD\\u061C\\u180E\\u200B-\\u200F' +
    '\\u2028-\\u202E\\u2060-\\u2069\\uFEFF\\u{E0000}-\\u{E007F}]', 'gu');

/** The text without what a person can't see. */
export function visible(text: string): string {
    return text.replace(/\r\n?/g, '\n').replace(INVISIBLE, '');
}

/** The address as the browser reads it, or null if it may not be opened. */
export function safeAddress(raw: string): string | null {
    if (!/^https:\/\//i.test(raw) || raw.length > 2000 || /\s/.test(raw)) return null;
    try {
        const url = new URL(raw);
        // A name before the host ("https://bank.com@evil.example") misleads.
        if (url.protocol !== 'https:' || url.username || url.password) return null;
        return url.href;
    } catch {
        return null;
    }
}

const LETTER = /[\p{L}\p{N}]/u;

/** Reads the text of one line or paragraph. */
export function inline(text: string, depth = 0): Inline[] {
    const out: Inline[] = [];
    let plain = '';
    const push = (node: Inline) => {
        if (plain) out.push({kind: 'text', text: plain});
        plain = '';
        out.push(node);
    };
    // Where a closing mark was looked for and not found, so that a line of many
    // opening marks is not searched again and again.
    const none = new Set<string>();
    const closing = (mark: string, from: number) => {
        if (none.has(mark)) return -1;
        const at = text.indexOf(mark, from);
        if (at < 0) none.add(mark);
        return at;
    };
    let i = 0;
    while (i < text.length) {
        const c = text[i];
        if (c === '`') {
            const end = closing('`', i + 1);
            if (end > i + 1) {
                push({kind: 'code', text: text.slice(i + 1, end)});
                i = end + 1;
                continue;
            }
        } else if ((c === '*' || c === '_') && depth < MAX_DEPTH) {
            const mark = text[i + 1] === c ? c + c : c;
            // "_" inside a word, as in a_file_name, marks nothing.
            const opens = c === '*' || i === 0 || !LETTER.test(text[i - 1]);
            const start = i + mark.length;
            const end = opens && start < text.length && text[start] !== ' ' ? closing(mark, start + 1) : -1;
            if (end > 0 && text[end - 1] !== ' ' && (c === '*' || !LETTER.test(text[end + mark.length] ?? ''))) {
                push({kind: mark.length === 2 ? 'bold' : 'italic', children: inline(text.slice(start, end), depth + 1)});
                i = end + mark.length;
                continue;
            }
        } else if (c === '[' && text[i - 1] !== '!' && depth < MAX_DEPTH) {
            const middle = closing('](', i + 1);
            const end = middle < 0 ? -1 : text.indexOf(')', middle + 2);
            const label = middle < 0 ? '' : text.slice(i + 1, middle);
            const address = end < 0 || label.includes('[') ? null : safeAddress(text.slice(middle + 2, end));
            if (address) {
                push({kind: 'link', children: inline(label, depth + 1), address});
                i = end + 1;
                continue;
            }
        } else if (c === 'h' && depth === 0 && text.startsWith('https://', i) && !LETTER.test(text[i - 1] ?? '') && text[i - 1] !== '(') {
            let end = i;
            while (end < text.length && end - i <= 2000 && !/[\s<>"'`|]/.test(text[end])) end++;
            while ('.,;:!?)]*_'.includes(text[end - 1])) end--;
            const address = safeAddress(text.slice(i, end));
            if (address) {
                push({kind: 'link', children: [], address});
                i = end;
                continue;
            }
        }
        plain += c;
        i++;
    }
    if (plain) out.push({kind: 'text', text: plain});
    return out;
}

const FENCE = /^\s{0,3}```/;
const HEADING = /^\s{0,3}#{1,6}\s+(.*)$/;
const ITEM = /^(\s*)(?:([-*+])|(\d{1,6})[.)])\s+(.*)$/;
const RULE = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;

function cells(line: string): string[] {
    return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|', MAX_COLUMNS).map(cell => cell.trim());
}

/** Reads a whole answer. */
export function parse(source: string): Block[] {
    const lines = visible(source).split('\n');
    const blocks: Block[] = [];
    let paragraph: string[] = [];
    const end = () => {
        if (paragraph.length) blocks.push({kind: 'paragraph', children: inline(paragraph.join('\n'))});
        paragraph = [];
    };
    for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        if (FENCE.test(line)) {
            end();
            const code: string[] = [];
            for (i++; i < lines.length && !FENCE.test(lines[i]); i++) code.push(lines[i]);
            blocks.push({kind: 'code', text: code.join('\n')});
            continue;
        }
        const heading = HEADING.exec(line);
        const item = ITEM.exec(line);
        if (!line.trim()) {
            end();
        } else if (heading) {
            end();
            blocks.push({kind: 'heading', children: inline(heading[1])});
        } else if (item) {
            end();
            const ordered = item[3] !== undefined;
            const entry = {indent: Math.min(3, Math.floor(item[1].length / 2)), children: inline(item[4])};
            const last = blocks[blocks.length - 1];
            if (last?.kind === 'list' && (last.ordered === ordered || entry.indent > 0)) last.items.push(entry);
            else blocks.push({kind: 'list', ordered, start: ordered ? Number(item[3]) : 1, items: [entry]});
        } else if (line.includes('|') && lines[i + 1]?.includes('-') && RULE.test(lines[i + 1])) {
            end();
            const head = cells(line).map(cell => inline(cell));
            const rows: Inline[][][] = [];
            for (i += 2; i < lines.length && lines[i].includes('|'); i++) {
                const row = cells(lines[i]);
                rows.push(head.map((_, column) => inline(row[column] ?? '')));
            }
            i--;
            blocks.push({kind: 'table', head, rows});
        } else {
            paragraph.push(line);
        }
    }
    end();
    return blocks;
}
