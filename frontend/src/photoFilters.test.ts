import { describe, expect, it } from 'vitest';
import { model, storage } from '../wailsjs/go/models';
import { filterPhotos, type PhotoFilters, type Scores } from './photoFilters';

const photos = ['a', 'b', 'c', 'd'].map(Path => model.Photo.createFrom({ Path }));
const scores: Scores = { a: { score: 0.2, faceCount: 1 }, b: { score: 0.9, faceCount: 0 }, c: { score: 0.6, faceCount: 2 } };
const people = [storage.FaceCluster.createFrom({ id: 1, photoPaths: ['a', 'c'] })];
const none: PhotoFilters = { sortByScore: false, minQuality: 0, hasFaces: false, people: [] };

describe('filterPhotos', () => {
    it.each<[string, Partial<PhotoFilters>, string]>([
        ['nothing', {}, 'abcd'],
        ['the order', { sortByScore: true }, 'bcad'],
        ['a minimum quality, which hides photos without a score', { minQuality: 60 }, 'bc'],
        ['faces', { hasFaces: true }, 'ac'],
        ['a person', { people: [1] }, 'ac'],
        ['a person who is gone', { people: [7] }, ''],
        ['everything together', { sortByScore: true, minQuality: 10, hasFaces: true, people: [1] }, 'ca'],
    ])('applies %s', (_name, filters, expected) => {
        const shown = filterPhotos(photos, scores, people, { ...none, ...filters });

        expect(shown.map(p => p.Path).join('')).toBe(expected);
        expect(photos.map(p => p.Path).join('')).toBe('abcd');
    });

    it('keeps the order it is given while new scores arrive, but filters by the new ones', () => {
        const before: Scores = { a: { score: 0.9, faceCount: 0 }, b: { score: 0.5, faceCount: 0 } };

        const shown = filterPhotos(photos, scores, people, { ...none, sortByScore: true, minQuality: 10 }, before);

        expect(shown.map(p => p.Path).join('')).toBe('abc');
    });
});
