import { describe, expect, it } from 'vitest';
import { model } from '../wailsjs/go/models';
import { filesOf, pairMarks, pairShots, shownAs } from './shots';

const list = (...paths: string[]) => paths.map(Path => model.Photo.createFrom({ Path }));

describe('pairShots', () => {
    it.each<[string, string[], string[], [string, string][]]>([
        ['a RAW and a JPEG', ['/a/1.CR3', '/a/1.jpg'], ['/a/1.jpg'], [['/a/1.jpg', '/a/1.CR3']]],
        ['whatever the case', ['/a/IMG_1.arw', '/a/img_1.JPEG'], ['/a/img_1.JPEG'], [['/a/img_1.JPEG', '/a/IMG_1.arw']]],
        ['a HEIC when there is no JPEG', ['/a/1.dng', '/a/1.HEIC'], ['/a/1.HEIC'], [['/a/1.HEIC', '/a/1.dng']]],
        ['the JPEG before the HEIC', ['/a/1.dng', '/a/1.heic', '/a/1.jpg'], ['/a/1.heic', '/a/1.jpg'], [['/a/1.jpg', '/a/1.dng']]],
        ['not across folders that differ in case', ['/Trip/1.nef', '/trip/1.jpg'], ['/Trip/1.nef', '/trip/1.jpg'], []],
        ['not across folders', ['/a/1.nef', '/b/1.jpg'], ['/a/1.nef', '/b/1.jpg'], []],
        ['not with two RAW files', ['/a/1.nef', '/a/1.dng', '/a/1.jpg'], ['/a/1.nef', '/a/1.dng', '/a/1.jpg'], []],
        ['not with two JPEGs', ['/a/1.nef', '/a/1.jpg', '/a/1.jpeg'], ['/a/1.nef', '/a/1.jpg', '/a/1.jpeg'], []],
        ['nothing without an ending', ['/a/1', '/a/1.jpg'], ['/a/1', '/a/1.jpg'], []],
    ])('%s', (_, paths, shown, raws) => {
        const pairs = pairShots(list(...paths));
        expect(pairs.photos.map(p => p.Path)).toEqual(shown);
        expect([...pairs.raws]).toEqual(raws);
    });
});

describe('pairMarks', () => {
    const raws = new Map([['j', 'r']]);
    const marks = (of: Partial<Parameters<typeof pairMarks>[0]> = {}) =>
        ({ picked: new Set<string>(), rejected: new Set<string>(), exported: new Set<string>(), ratings: {}, ...of });

    it('takes a pick and an export from either file, and the higher stars', () => {
        const got = pairMarks(marks({ picked: new Set(['r']), exported: new Set(['r']), ratings: { j: 2, r: 4 } }), raws);
        expect([got.picked.has('j'), got.exported.has('j'), got.ratings.j]).toEqual([true, true, 4]);
    });

    it('leaves the hidden file out, so that the marks count photos', () => {
        const got = pairMarks(marks({ picked: new Set(['j', 'r']), ratings: { j: 1, r: 1 } }), raws);
        expect([...got.picked]).toEqual(['j']);
        expect(Object.keys(got.ratings)).toEqual(['j']);
    });

    it('is rejected only if both files are', () => {
        expect(pairMarks(marks({ rejected: new Set(['j']) }), raws).rejected.has('j')).toBe(false);
        expect(pairMarks(marks({ rejected: new Set(['j', 'r']) }), raws).rejected.has('j')).toBe(true);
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
