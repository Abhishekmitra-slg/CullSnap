import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { model } from '../../wailsjs/go/models';
import type { Marks } from './useMarks';
import { usePairs } from './usePairs';

const files = ['/a/1.cr3', '/a/1.jpg', '/a/2.jpg'].map(Path => model.Photo.createFrom({ Path }));

function setup(picked: string[] = [], ratings: Record<string, number> = {}, on = true, rejected: string[] = []) {
    const marks = {
        picked: new Set(picked), rejected: new Set(rejected), exported: new Set<string>(), ratings,
        setFlag: vi.fn(), togglePick: vi.fn(), setRating: vi.fn(), rate: vi.fn(), markExported: vi.fn(),
    };
    const { result } = renderHook(() => usePairs(on, files, marks as unknown as Marks));
    return { pairs: result.current, marks };
}

const paths = (photos: model.Photo[]) => photos.map(p => p.Path);

describe('usePairs', () => {
    it('shows a pair as its JPEG and marks both files', () => {
        const { pairs, marks } = setup();
        expect(paths(pairs.one(files))).toEqual(['/a/1.jpg', '/a/2.jpg']);
        pairs.togglePick(['/a/1.jpg']);
        expect(marks.togglePick).toHaveBeenCalledWith(['/a/1.jpg', '/a/1.cr3']);
        pairs.rate(['/a/1.jpg'], 3);
        expect(marks.rate).toHaveBeenCalledWith(['/a/1.jpg', '/a/1.cr3'], 3);
    });

    it('says when the two files have other stars, and gives both the ones pressed', () => {
        const { pairs, marks } = setup([], { '/a/1.jpg': 4, '/a/1.cr3': 2 });
        expect(pairs.starNotes.get('/a/1.jpg')).toBe('Stars differ: JPG 4, CR3 2');
        pairs.rate(['/a/1.jpg'], 4);
        expect(marks.setRating).toHaveBeenCalledWith(['/a/1.jpg', '/a/1.cr3'], 4);
    });

    it('takes away what is shown when only one file has it', () => {
        const { pairs, marks } = setup(['/a/1.cr3'], { '/a/1.cr3': 4 });
        pairs.togglePick(['/a/1.jpg']);
        expect(marks.setFlag).toHaveBeenCalledWith(['/a/1.jpg', '/a/1.cr3'], 'none');
        pairs.rate(['/a/1.jpg'], 4);
        expect(marks.setRating).toHaveBeenCalledWith(['/a/1.jpg', '/a/1.cr3'], 0);
    });

    it.each<[string, string[], string[]]>([
        ['a JPEG rejected alone', ['/a/1.jpg'], ['/a/1.jpg']],
        ['a RAW rejected alone', ['/a/1.cr3'], ['/a/1.cr3']],
        ['a rejected pair', ['/a/1.jpg', '/a/1.cr3'], []],
        ['a photo without a pair', ['/a/2.jpg'], []],
    ])('names the file that a move of the rejects leaves: %s', (_, rejected, expected) => {
        expect(setup([], {}, true, rejected).pairs.halfRejected).toEqual(expected);
    });

    it.each<[string, string[], string[]]>([
        ['a picked pair is its JPEG', ['/a/1.jpg', '/a/1.cr3'], ['/a/1.jpg']],
        ['a RAW picked alone is taken too', ['/a/1.cr3'], ['/a/1.cr3', '/a/1.jpg']],
        ['other photos are as they are', ['/a/2.jpg'], ['/a/2.jpg']],
    ])('exports the picks: %s', (_, picked, expected) => {
        expect(paths(setup(picked).pairs.picks(files))).toEqual(expected);
    });

    it('leaves everything as it is when switched off', () => {
        const { pairs, marks } = setup(['/a/1.cr3'], {}, false);
        expect(pairs.one(files)).toBe(files);
        pairs.togglePick(['/a/1.jpg']);
        expect(marks.togglePick).toHaveBeenCalledWith(['/a/1.jpg']);
    });
});
