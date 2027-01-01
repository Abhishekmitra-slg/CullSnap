import { describe, expect, it } from 'vitest';
import { match, prepare } from './match';

const items = prepare([
    { label: 'Export the video of a Live Photo' },
    { label: 'Pick', words: 'select keep' },
    { label: 'Reject' },
    { label: 'IMG_0042.CR3' },
    { label: 'Photo size in the grid' },
]);
const found = (query: string, limit = 50) => match(items, query, limit).map(i => i.label);

describe('match', () => {
    it.each<[string, string[]]>([
        ['', ['Export the video of a Live Photo', 'Pick', 'Reject', 'IMG_0042.CR3', 'Photo size in the grid']],
        ['keep', ['Pick']],
        ['0042', ['IMG_0042.CR3']],
        ['photo vid', ['Export the video of a Live Photo']],
        ['ject', ['Reject']],
        ['nothing', []],
    ])('finds %j', (query, labels) => {
        expect(found(query)).toEqual(labels);
    });

    it('puts starts of words first', () => {
        const some = prepare([{ label: 'Unpick' }, { label: 'Pick' }]);
        expect(match(some, 'pick', 50).map(i => i.label)).toEqual(['Pick', 'Unpick']);
    });

    it.each([['NFD'], ['NFC']])('finds a name stored as %s, however it is typed', form => {
        const names = prepare([{ label: 'café.jpg'.normalize(form) }]);
        for (const typed of ['NFD', 'NFC']) expect(match(names, 'café'.normalize(typed), 50)).toHaveLength(1);
    });

    it('stops at the limit', () => {
        expect(found('', 2)).toHaveLength(2);
    });

    it('searches 5,000 file names in under 10 ms', () => {
        const many = prepare(Array.from({ length: 5000 }, (_, i) => ({ label: `DSC_${String(i).padStart(4, '0')}.NEF` })));
        match(many, 'warm up', 50);
        const before = performance.now();
        for (let i = 0; i < 10; i++) match(many, 'dsc 49', 50);
        expect((performance.now() - before) / 10).toBeLessThan(10);
    });
});
