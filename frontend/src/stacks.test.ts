import { describe, expect, it } from 'vitest';
import type { model } from '../wailsjs/go/models';
import { stackPhotos, type SimilarShots } from './stacks';

const list = (...names: string[]) => names.map(Path => ({ Path }) as model.Photo);
const group = (...names: string[]): SimilarShots => ({ shots: names.map(n => ({ paths: [n], keep: n.endsWith('*') })) });
const all = list('a', 'b', 'c*', 'd', 'e');

describe('stackPhotos', () => {
    const cases: [string, string[], SimilarShots[], string[], string[], (string | undefined)[]][] = [
        ['no groups', ['a', 'b', 'c*'], [], [], ['a', 'b', 'c*'], [undefined, undefined, undefined]],
        ['shows the one that stays, at the first place', ['a', 'b', 'c*', 'd'], [group('b', 'c*')], [], ['a', 'c*', 'd'], [undefined, '2', undefined]],
        ['else the first', ['a', 'b', 'd'], [group('b', 'd')], [], ['a', 'b'], [undefined, '2']],
        ['brings an open one together', ['b', 'a', 'd'], [group('b', 'd')], ['b'], ['b', 'd', 'a'], ['2', undefined, undefined]],
        ['says what a filter hides', ['a', 'd'], [group('b', 'c*', 'd')], [], ['a', 'd'], [undefined, '1 of 3']],
        ['is no stack with one photo left in the folder', ['a', 'b'], [group('b', 'gone')], [], ['a', 'b'], [undefined, undefined]],
    ];
    it.each(cases)('%s', (_, shown, groups, open, want, counts) => {
        const result = stackPhotos(list(...shown), all, groups, new Set(open));
        expect(result.photos.map(p => p.Path)).toEqual(want);
        expect(result.photos.map(p => result.cells.get(p.Path)?.count)).toEqual(counts);
    });

    it('names the stack of each hidden photo', () => {
        const { hidden } = stackPhotos(all, all, [group('a', 'b', 'c*')], new Set());
        expect([...hidden]).toEqual([['a', 'a'], ['b', 'a']]);
    });

    it('takes a shot as whichever of its files is shown', () => {
        const pair: SimilarShots = { shots: [{ paths: ['a.cr2', 'a'], keep: true }, { paths: ['b'], keep: false }] };
        const { cells } = stackPhotos(all, all, [pair], new Set());
        expect(cells.get('a')).toEqual({ id: 'a.cr2', open: false, count: '2' });
    });
});
