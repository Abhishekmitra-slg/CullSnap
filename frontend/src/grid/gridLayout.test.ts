import { describe, expect, it } from 'vitest';
import { arrange, clampCell } from './gridLayout';

describe('arrange', () => {
    it.each<[string, number, number, number, number, number, number]>([
        ['as many columns as fit', 800, 160, 10, 4, 3, 195],
        ['cells share what is left over', 340, 160, 2, 2, 1, 167],
        ['one column narrower than the size', 120, 160, 3, 1, 3, 120],
        ['no photos', 800, 160, 0, 4, 0, 195],
    ])('%s', (_name, width, size, count, columns, rows, cell) => {
        expect(arrange(width, size, count)).toMatchObject({ columns, rows, cell });
    });

    it('keeps the picture square', () => {
        const { cell, picture, rowHeight } = arrange(800, 160, 1);
        expect(picture).toBe(cell - 12);
        expect(rowHeight).toBe(picture + 40);
    });
});

describe('clampCell', () => {
    it.each([[0, 96], [161, 160], [165, 168], [9000, 320]])('%d becomes %d', (size, expected) => {
        expect(clampCell(size)).toBe(expected);
    });
});
