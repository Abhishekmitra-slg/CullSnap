import { describe, expect, it } from 'vitest';
import {Photo} from './backend';
import { filesOf, pairMarks, pairShots, shownAs } from './shots';
// Read as text: the interface job builds with a copy of frontend/ alone, where the
// type check would not find a file outside it.
import casesText from '../../internal/shoot/testdata/pairs.json?raw';

const list = (...paths: string[]) => paths.map(Path => Photo.createFrom({ Path }));

interface FileCase {
    picked?: boolean;
    rejected?: boolean;
    exported?: boolean;
    stars?: number;
}

const cases = JSON.parse(casesText) as {
    pairs: { name: string; paths: string[]; shown: string[]; raws: [string, string][] }[];
    marks: { name: string; shown: FileCase; raw: FileCase; want: FileCase }[];
};

// The cases that the backend's index passes too (internal/shoot), so that the two
// cannot drift.
describe('pairShots', () => {
    it.each(cases.pairs)('$name', ({ paths, shown, raws }) => {
        const pairs = pairShots(list(...paths));
        expect(pairs.photos.map(p => p.Path)).toEqual(shown);
        expect([...pairs.raws]).toEqual(raws);
    });
});

describe('pairMarks', () => {
    const raws = new Map([['j', 'r']]);
    const marks = (files: Record<string, FileCase> = {}) => {
        const of = (has: (file: FileCase) => boolean | undefined) =>
            new Set(Object.entries(files).filter(([, file]) => has(file)).map(([path]) => path));
        return {
            picked: of(file => file.picked),
            rejected: of(file => file.rejected),
            exported: of(file => file.exported),
            ratings: Object.fromEntries(Object.entries(files).flatMap(([path, file]) => file.stars ? [[path, file.stars]] : [])),
        };
    };

    it.each(cases.marks)('$name', ({ shown, raw, want }) => {
        const got = pairMarks(marks({ j: shown, r: raw }), raws);
        // The hidden file is left out, so that the marks count photos.
        expect(got).toEqual(marks({ j: want }));
    });

    it('gives a mark to both files', () => {
        expect(filesOf(['j', 'x'], raws)).toEqual(['j', 'r', 'x']);
    });
});

describe('shownAs', () => {
    const raws = new Map([['/p/a.jpg', '/p/a.cr3']]);

    it.each([
        ['/p/a.cr3', '/p/a.jpg'],
        ['/p/a.jpg', '/p/a.jpg'],
        ['/p/b.cr3', '/p/b.cr3'],
    ])('shows %s as %s', (file, shown) => {
        expect(shownAs(file, raws)).toBe(shown);
    });
});
