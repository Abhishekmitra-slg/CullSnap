import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { model } from '../../wailsjs/go/models';
import type { Marks } from './useMarks';
import { usePairs } from './usePairs';

const files = ['/a/1.cr3', '/a/1.jpg', '/a/2.jpg'].map(Path => model.Photo.createFrom({ Path }));

function setup(picked: string[] = [], ratings: Record<string, number> = {}, on = true) {
    const marks = {
        picked: new Set(picked), rejected: new Set<string>(), exported: new Set<string>(), ratings,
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

    it('takes away what is shown when only one file has it', () => {
        const { pairs, marks } = setup(['/a/1.cr3'], { '/a/1.cr3': 4 });
        pairs.togglePick(['/a/1.jpg']);
        expect(marks.setFlag).toHaveBeenCalledWith(['/a/1.jpg', '/a/1.cr3'], 'none');
        pairs.rate(['/a/1.jpg'], 4);
        expect(marks.setRating).toHaveBeenCalledWith(['/a/1.jpg', '/a/1.cr3'], 0);
    });

    it.each<[string, string[], string[]]>([
        ['a picked pair is its JPEG', ['/a/1.jpg', '/a/1.cr3'], ['/a/1.jpg']],
        ['a RAW picked alone is taken too', ['/a/1.cr3'], ['/a/1.cr3', '/a/1.jpg']],
        ['other photos are as they are', ['/a/2.jpg'], ['/a/2.jpg']],
    ])('exports the picks: %s', (_, picked, expected) => {
        expect(paths(setup(picked).pairs.picks(files))).toEqual(expected);
    });

    it('ends the pick of the RAW with the export of its JPEG', () => {
        const { pairs, marks } = setup(['/a/1.jpg', '/a/1.cr3']);
        pairs.markExported(['/a/1.jpg']);
        expect(marks.markExported).toHaveBeenCalledWith(['/a/1.jpg']);
        expect(marks.setFlag).toHaveBeenCalledWith(['/a/1.cr3'], 'none');
    });

    it('leaves everything as it is when switched off', () => {
        const { pairs, marks } = setup(['/a/1.cr3'], {}, false);
        expect(pairs.one(files)).toBe(files);
        pairs.togglePick(['/a/1.jpg']);
        expect(marks.togglePick).toHaveBeenCalledWith(['/a/1.jpg']);
    });
});
