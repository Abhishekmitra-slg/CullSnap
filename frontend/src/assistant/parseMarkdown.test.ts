import {describe, expect, it} from 'vitest';
import {inline, parse, safeAddress, visible} from './parseMarkdown';

describe('visible', () => {
    it('drops what a person cannot see but that changes what is read', () => {
        expect(visible('a\u0000b\u001bc\u202Ed\u2066e\u200Bf\uFEFFg\u{E0041}h\u00ADi\r\nj\tk')).toBe('abcdefghi\nj\tk');
    });
});

describe('safeAddress', () => {
    it.each([
        'http://example.com', 'javascript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', 'https://a b',
        'https://bank.com@evil.example', 'https://user:pw@example.com', '//example.com', 'https://', `https://example.com/${'a'.repeat(3000)}`,
    ])('refuses %s', raw => expect(safeAddress(raw)).toBeNull());
    it('shows the host as the browser reads it', () => {
        expect(safeAddress('https://аpple.com/x')).toBe('https://xn--pple-43d.com/x');
    });
});

describe('inline', () => {
    it.each([
        ['my_file_name_here', [{kind: 'text', text: 'my_file_name_here'}]],
        ['2 * 3 * 4', [{kind: 'text', text: '2 * 3 * 4'}]],
        ['**open', [{kind: 'text', text: '**open'}]],
        ['<img src=x onerror=alert(1)>', [{kind: 'text', text: '<img src=x onerror=alert(1)>'}]],
        ['![a](https://example.com/p.png)', [{kind: 'text', text: '![a](https://example.com/p.png)'}]],
        ['[x](javascript:alert(1))', [{kind: 'text', text: '[x](javascript:alert(1))'}]],
    ])('reads %j', (source, want) => expect(inline(source)).toEqual(want));

    it('reads marks and links', () => {
        expect(inline('**a** _b_ `*c*` [d](https://e.example/) see https://f.example/g.')).toEqual([
            {kind: 'bold', children: [{kind: 'text', text: 'a'}]}, {kind: 'text', text: ' '},
            {kind: 'italic', children: [{kind: 'text', text: 'b'}]}, {kind: 'text', text: ' '},
            {kind: 'code', text: '*c*'}, {kind: 'text', text: ' '},
            {kind: 'link', children: [{kind: 'text', text: 'd'}], address: 'https://e.example/'},
            {kind: 'text', text: ' see '},
            {kind: 'link', children: [], address: 'https://f.example/g'},
            {kind: 'text', text: '.'},
        ]);
    });
});

describe('parse', () => {
    it('reads blocks', () => {
        const blocks = parse('# T\n\none\ntwo\n\n- a\n  - b\n3. c\n\n```\n<x>\n```\n| h | i |\n|---|---|\n| 1 |\n');
        expect(blocks.map(b => b.kind)).toEqual(['heading', 'paragraph', 'list', 'list', 'code', 'table']);
        const table = blocks[5];
        expect(table.kind === 'table' && table.rows[0]).toHaveLength(2);
        const list = blocks[3];
        expect(list.kind === 'list' && list.start).toBe(3);
    });

    it('keeps an open code block, and columns within bounds', () => {
        expect(parse('```\na')).toEqual([{kind: 'code', text: 'a'}]);
        const [table] = parse(`${'a|'.repeat(50)}\n${'-|'.repeat(50)}\n`);
        expect(table.kind === 'table' && table.head.length).toBe(12);
    });

    it('keeps rows within bounds, and the rest as text', () => {
        const blocks = parse(`a|b\n-|-\n${'1|2\n'.repeat(300)}`);
        expect(blocks.map(b => b.kind)).toEqual(['table', 'paragraph']);
        expect(blocks[0].kind === 'table' && blocks[0].rows.length).toBe(200);
    });

    it.each([
        ['spaces after a bar', `a|b\n|${' '.repeat(200_000)}x-`],
        ['spaces alone', `a|b\n${' '.repeat(200_000)}x-`],
        ['bars and spaces', `a|b\n${'| '.repeat(100_000)}x-`],
        ['many brackets before one end', `${'['.repeat(200_000)}](https://example.com/)`],
        ['a very long address', `${'[a'.repeat(50_000)}](${'x'.repeat(100_000)})`],
    ])('reads %s quickly', (_, text) => {
        const began = performance.now();
        parse(text);
        expect(performance.now() - began).toBeLessThan(1000);
    });

    // Text made to be slow to read: every mark opens and none closes.
    it.each(['**a ', '[', '`', '_a ', '](', 'https://', '|', '- ', '> '])('reads 200,000 characters of %j quickly', piece => {
        const text = piece.repeat(Math.ceil(200_000 / piece.length));
        const began = performance.now();
        parse(text);
        expect(performance.now() - began).toBeLessThan(3000);
    });
});
