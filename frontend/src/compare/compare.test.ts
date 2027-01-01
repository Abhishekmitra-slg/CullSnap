import { describe, expect, it } from 'vitest';
import type { model } from '../../wailsjs/go/models';
import { compareWith, firstPlaces, losers, nextCandidate, originalsFor } from './compare';

const list = (...names: string[]) => names.map(n => ({ Path: n, IsVideo: n.startsWith('v') }) as model.Photo);
const paths = (photos: model.Photo[]) => photos.map(p => p.Path);
const eight = ['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'];

describe('compareWith', () => {
    it.each<[string, string, string[], string[], string[]]>([
        ['the selected photos', 'a', ['c', 'd'], ['a', 'b'], ['c', 'd']],
        ['else the group of the current one', 'a', [], ['a', 'e', 'b'], ['a', 'e', 'b']],
        ['else it and the next one', 'b', [], [], ['b', 'c']],
        ['the one before for the last', 'd', [], [], ['c', 'd']],
        ['without videos', 'b', ['v1', 'b'], [], ['b', 'c']],
        ['nothing for a video', 'v1', [], [], []],
    ])('takes %s', (_, current, selected, group, want) => {
        const all = list('a', 'b', 'c', 'd', 'v1');
        expect(paths(compareWith(current, all, list(...selected), list(...group)))).toEqual(want);
    });
});

describe('places', () => {
    it('hold six with the starting photo among them', () => {
        expect(firstPlaces(eight, 'a')).toEqual(eight.slice(0, 6));
        expect(firstPlaces(eight, 'h')).toEqual(eight.slice(2));
        expect(firstPlaces(['a', 'b'], 'b')).toEqual(['a', 'b']);
    });

    it('take the next photo that is in none', () => {
        const places = eight.slice(0, 6);
        expect(nextCandidate(eight, places, 'b', 1)).toBe('g');
        expect(nextCandidate(eight, places, 'b', -1)).toBe('b');
        expect(nextCandidate(eight, ['g', 'b'], 'g', -1)).toBe('f');
    });
});

describe('losers', () => {
    it('are those without a pick, a reject or a star', () => {
        const marks = { picked: new Set(['b']), rejected: new Set(['c']), ratings: { d: 3 } };
        expect(losers(['a', 'b', 'c', 'd', 'e'], 'a', marks)).toEqual(['e']);
    });
});

describe('originalsFor', () => {
    it('loads the focused one first and stops at 120 megapixels', () => {
        expect([...originalsFor(['a', 'b', 'c'], 'c', () => 45_000_000)]).toEqual(['c', 'a']);
        expect([...originalsFor(['a', 'b'], 'b', () => 200_000_000)]).toEqual(['b']);
    });
});
