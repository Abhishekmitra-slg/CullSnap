import type { MarkMaker } from '../backend';
import { describe, expect, it } from 'vitest';
import {FaceCluster, Photo} from '../backend';
import { applyFilters, inRun, filterNames, NO_FILTERS, passes, sortPhotos, type Facts, type Filters, type Order } from './filtering';

const photo = (name: string, extra: Partial<Photo> = {}) => Photo.createFrom({ Path: `/p/${name}`, ...extra });
const photos = [
    photo('IMG_10.jpg'),
    photo('IMG_2.CR3', { isRAW: true }),
    photo('IMG_3.mov', { IsVideo: true }),
    photo('IMG_4.jpg'),
];
const facts: Facts = {
    picked: new Set(['/p/IMG_10.jpg']),
    rejected: new Set(['/p/IMG_2.CR3']),
    exported: new Set(['/p/IMG_3.mov']),
    ratings: { '/p/IMG_10.jpg': 4, '/p/IMG_2.CR3': 2 },
    scores: { '/p/IMG_10.jpg': { score: 0.5, faceCount: 0 }, '/p/IMG_4.jpg': { score: 0.9, faceCount: 2 } },
    people: [FaceCluster.createFrom({ id: 7, photoPaths: ['/p/IMG_4.jpg', '/p/IMG_4.jpg'] })],
};
const names = (list: Photo[]) => list.map(p => p.Path.slice(3));
const only = (change: Partial<Filters>) => ({ ...NO_FILTERS, ...change });

describe('applyFilters', () => {
    it.each<[string, Partial<Filters>, string[]]>([
        ['nothing chosen', {}, ['IMG_10.jpg', 'IMG_2.CR3', 'IMG_3.mov', 'IMG_4.jpg']],
        ['at least 2 stars', { stars: { mode: 'atLeast', stars: 2 } }, ['IMG_10.jpg', 'IMG_2.CR3']],
        ['exactly 2 stars', { stars: { mode: 'exactly', stars: 2 } }, ['IMG_2.CR3']],
        ['no stars', { stars: { mode: 'none' } }, ['IMG_3.mov', 'IMG_4.jpg']],
        ['picked', { flag: 'picked' }, ['IMG_10.jpg']],
        ['rejected', { flag: 'rejected' }, ['IMG_2.CR3']],
        ['unreviewed', { flag: 'unreviewed' }, ['IMG_4.jpg']],
        ['RAW', { type: 'raw' }, ['IMG_2.CR3']],
        ['exported', { exported: true }, ['IMG_3.mov']],
        ['faces', { hasFaces: true }, ['IMG_4.jpg']],
        ['a person', { people: [7] }, ['IMG_4.jpg']],
        ['a minimum score', { minScore: 60 }, ['IMG_4.jpg']],
        ['two chips', { type: 'jpeg', flag: 'picked' }, ['IMG_10.jpg']],
    ])('%s', (_name, change, expected) => {
        expect(names(applyFilters(photos, only(change), facts).shown)).toEqual(expected);
    });

    it('keeps the current photo although it no longer passes', () => {
        const { shown } = applyFilters(photos, only({ flag: 'picked' }), facts, '/p/IMG_4.jpg');

        expect(names(shown)).toEqual(['IMG_10.jpg', 'IMG_4.jpg']);
    });

    it('counts for each chip what its choices would leave with the other chips', () => {
        const { counts } = applyFilters(photos, only({ type: 'jpeg' }), facts, '/p/IMG_3.mov');

        // Its own chip does not narrow the types down, but it narrows everything else.
        expect(counts.type).toEqual({ any: 4, raw: 1, jpeg: 2, video: 1 });
        expect(counts.flag).toEqual({ any: 2, picked: 1, unreviewed: 1, rejected: 0 });
        expect(counts.atLeast).toEqual([1, 1, 1, 1, 0]);
        expect(counts.noStars).toBe(1);
        expect(counts.people).toEqual({ 7: 1 });
    });
});

describe('sortPhotos', () => {
    const takenAt = new Map([
        ['/p/IMG_10.jpg', '2026-01-01T10:00:00'], ['/p/IMG_2.CR3', '2026-01-01T12:00:00'],
        ['/p/IMG_3.mov', '2026-01-01T09:00:00'], ['/p/IMG_4.jpg', '2026-01-01T10:00:00'],
    ]);

    it.each<[Order, string[]]>([
        ['time', ['IMG_3.mov', 'IMG_4.jpg', 'IMG_10.jpg', 'IMG_2.CR3']],
        ['name', ['IMG_2.CR3', 'IMG_3.mov', 'IMG_4.jpg', 'IMG_10.jpg']],
        ['stars', ['IMG_10.jpg', 'IMG_2.CR3', 'IMG_3.mov', 'IMG_4.jpg']],
        ['score', ['IMG_4.jpg', 'IMG_10.jpg', 'IMG_2.CR3', 'IMG_3.mov']],
    ])('by %s', (order, expected) => {
        expect(names(sortPhotos(photos, order, { ...facts, takenAt }))).toEqual(expected);
    });

    it('is by name while the capture times are being read', () => {
        expect(names(sortPhotos(photos, 'time', { ...facts, takenAt: null }))).toEqual(['IMG_2.CR3', 'IMG_3.mov', 'IMG_4.jpg', 'IMG_10.jpg']);
    });
});

describe('passes', () => {
    it('says of one photo what applyFilters says of the list', () => {
        const filters = only({ people: [7] });
        expect(photos.filter(p => passes(p, filters, facts))).toEqual(applyFilters(photos, filters, facts).shown);
    });
});

describe('filterNames', () => {
    it.each<[string, Partial<Filters>, string[]]>([
        ['nothing', {}, []],
        ['stars', { stars: { mode: 'atLeast', stars: 3 } }, ['at least 3 stars']],
        ['one star', { stars: { mode: 'exactly', stars: 1 } }, ['exactly 1 star']],
        ['the rest', { stars: { mode: 'none' }, flag: 'picked', type: 'raw', exported: true, hasFaces: true, people: [7, 8], minScore: 50 },
            ['no stars', 'picked', 'RAW', 'exported', 'has faces', 'P7 or P8', 'AI score 50 or more']],
    ])('names %s', (_, change, want) => {
        expect(filterNames(only(change), id => `P${id}`)).toEqual(want);
    });
});

describe('the order by time', () => {
    it('takes the date of the file for a photo without a capture time', () => {
        const list = [photo('a.jpg', { TakenAt: '2026-05-02T10:00:00+02:00' }), photo('b.jpg'), photo('c.jpg')];
        const takenAt = new Map([['/p/b.jpg', '2026-05-03T09:00:00.000'], ['/p/c.jpg', '2026-05-01T09:00:00.000']]);

        expect(names(sortPhotos(list, 'time', { ratings: {}, scores: {}, takenAt }))).toEqual(['c.jpg', 'a.jpg', 'b.jpg']);
    });
});

describe('a photo that stands for its RAW file', () => {
    const photos = [Photo.createFrom({ Path: '/a/1.jpg' }), Photo.createFrom({ Path: '/a/2.jpg' })];
    const facts = {
        picked: new Set<string>(), rejected: new Set<string>(), exported: new Set<string>(), ratings: {}, scores: {}, people: [],
        withRAW: new Map([['/a/1.jpg', '/a/1.cr3']]),
    };

    it('is found and counted as a RAW and as a JPEG', () => {
        const raw = applyFilters(photos, { ...NO_FILTERS, type: 'raw' }, facts);
        expect(raw.shown.map(p => p.Path)).toEqual(['/a/1.jpg']);
        expect(raw.counts.type).toEqual({ any: 2, raw: 1, jpeg: 2, video: 0 });
    });
});

describe('the photos of one AI run', () => {
    it('are found by their own path or that of the RAW file they stand for', () => {
        const facts = {withRAW: new Map([['/p/a.jpg', '/p/a.cr3']])};
        expect(inRun('/p/a.jpg', new Set(['/p/a.cr3']), facts)).toBe(true);
        expect(inRun('/p/b.jpg', new Set(['/p/b.jpg']), facts)).toBe(true);
        expect(inRun('/p/c.jpg', new Set(['/p/a.cr3']), facts)).toBe(false);
    });
});

describe('Marked by', () => {
    const shots = ['/a/1.jpg', '/a/2.jpg', '/a/3.jpg'].map(Path => Photo.createFrom({ Path }));
    const mark = (part: Partial<MarkMaker>): MarkMaker => ({ path: '', flag: '', flagBy: '', stars: 0, starsBy: '', ...part });
    // 2.jpg stands for a RAW file, and 3.jpg has a mark that is nobody's.
    const known: Facts = {
        ...facts,
        picked: new Set(['/a/1.jpg', '/a/3.jpg']),
        rejected: new Set(),
        ratings: { '/a/1.jpg': 2, '/a/2.jpg': 4 },
        withRAW: new Map([['/a/2.jpg', '/a/2.cr3']]),
        makers: {
            '/a/1.jpg': mark({ flag: 'pick', flagBy: 'assistant', stars: 2, starsBy: 'person' }),
            // Neither of these two is on screen: the pair is not rejected, and has
            // the higher stars of the JPEG.
            '/a/2.cr3': mark({ flag: 'reject', flagBy: 'assistant', stars: 1, starsBy: 'person' }),
            '/a/2.jpg': mark({ stars: 4, starsBy: 'connection' }),
        },
    };

    it.each([
        ['any', ['/a/1.jpg', '/a/2.jpg', '/a/3.jpg']],
        ['person', ['/a/1.jpg']],
        ['assistant', ['/a/1.jpg']],
        ['connection', ['/a/2.jpg']],
    ] as const)('%s', (markedBy, paths) => {
        const { shown, counts } = applyFilters(shots, { ...NO_FILTERS, markedBy }, known);
        expect(shown.map(p => p.Path)).toEqual(paths);
        expect(counts.markedBy).toEqual({ any: 3, person: 1, assistant: 1, connection: 1 });
    });

    it('counts a reject of a pair once both files have it', () => {
        const both = { ...known, rejected: new Set(['/a/2.jpg']) };
        const { shown } = applyFilters(shots, { ...NO_FILTERS, markedBy: 'assistant' }, both);
        expect(shown.map(p => p.Path)).toEqual(['/a/1.jpg', '/a/2.jpg']);
    });

    it('is named with the other filters', () => {
        expect(filterNames({ ...NO_FILTERS, markedBy: 'assistant' }, String)).toEqual(['marked by an assistant']);
    });
});
