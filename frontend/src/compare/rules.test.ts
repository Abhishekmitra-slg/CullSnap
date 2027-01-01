import { describe, expect, it } from 'vitest';
import type { app, model } from '../../wailsjs/go/models';
import { compareWith, firstPlaces, losers, nextCandidate, originalsFor, planMoves, reviewGroups } from './rules';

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

describe('similar shots', () => {
    const group = (...files: [string, boolean][]) => ({
        shots: files.map(([name, keep]) => ({ keep, files: [{ Path: name }], sidecars: [] })),
    }) as unknown as app.SimilarGroup;
    const stored = [group(['a', true], ['b', false], ['c', false], ['d', false]), group(['e', true], ['gone', false])];
    const present = list('a', 'b', 'c', 'd', 'e');

    it('are the groups with two photos that are still there', () => {
        const groups = reviewGroups(stored, present);
        expect(groups.map(g => g.paths)).toEqual([['a', 'b', 'c', 'd']]);
        expect([...groups[0].kept]).toEqual(['a']);
    });

    it('move neither what stays nor what is picked or rejected', () => {
        const marks = { picked: new Set(['b']), rejected: new Set(['c']), ratings: {} };
        const { plan, rejected } = planMoves(reviewGroups(stored, present), marks, present);
        expect(plan.map(g => [g.stays.map(s => s.files[0].Path), g.move.map(s => s.files[0].Path)]))
            .toEqual([[['a', 'b'], ['d']]]);
        expect(rejected).toBe(1);
    });

    it('do not move a starred shot', () => {
        const marks = { picked: new Set<string>(), rejected: new Set<string>(), ratings: { d: 2 } };
        const { plan } = planMoves(reviewGroups(stored, present), marks, present);
        expect(plan.flatMap(g => g.move.map(s => s.files[0].Path))).not.toContain('d');
    });

    it('do not move a Live Photo whose video is starred', () => {
        const live = reviewGroups(stored, present);
        const shot = live.flatMap(g => g.shots).find(s => s.files[0].Path === 'd')!;
        shot.sidecars = ['d.mov'];
        const marks = { picked: new Set<string>(), rejected: new Set<string>(), ratings: { 'd.mov': 2 } };
        const { plan } = planMoves(live, marks, present);
        expect(plan.flatMap(g => g.move.map(s => s.files[0].Path))).not.toContain('d');
    });

    it('take nothing from a group where nothing would stay', () => {
        const kept = reviewGroups(stored, present).flatMap(g => [...g.kept]);
        const marks = { picked: new Set<string>(), rejected: new Set(kept), ratings: {} };
        expect(planMoves(reviewGroups(stored, present), marks, present).plan).toEqual([]);
    });
});
