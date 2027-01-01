import { describe, expect, it } from 'vitest';
import { DEFAULT_LAYOUT, DIVIDER, fitPanes, Layout, paneRange, parseLayout } from './layout';

const open: Layout = { ...DEFAULT_LAYOUT, hidden: { sidebar: false, inspector: false } };

describe('fitPanes', () => {
    it('gives the photo at least half of a 1440 px window at first', () => {
        const widths = fitPanes(1440, DEFAULT_LAYOUT);
        expect(widths).toEqual({ sidebar: 220, grid: 432, inspector: 0 });
        expect(1440 - widths.sidebar - widths.grid - 2 * DIVIDER).toBeGreaterThanOrEqual(720);
    });

    it.each([
        ['the grid first', 1200, { sidebar: 220, grid: 365, inspector: 300 }],
        ['then the inspector', 1100, { sidebar: 220, grid: 280, inspector: 285 }],
        ['and the sidebar last', 1040, { sidebar: 185, grid: 280, inspector: 260 }],
    ])('takes width from %s', (_, width, expected) => {
        expect(fitPanes(width, { ...open, grid: 500 })).toEqual(expected);
    });

    it('has no grid column in view Grid', () => {
        expect(fitPanes(1440, { ...open, view: 'grid' }).grid).toBe(0);
    });
});

describe('paneRange', () => {
    it('stops before the photo gets too narrow', () => {
        expect(paneRange('grid', 1100, DEFAULT_LAYOUT)).toEqual({ min: 280, max: 570 });
        expect(paneRange('sidebar', 1100, open).max).toBe(220);
        expect(paneRange('sidebar', 2560, open).max).toBe(320);
    });
});

describe('parseLayout', () => {
    it('reads what was saved', () => {
        const saved: Layout = { sidebar: 200, grid: 400, inspector: 320, hidden: { sidebar: true, inspector: false }, view: 'grid', cell: 240, order: 'stars', pairs: false, advance: true, strip: true, canvas: 'grey' };
        expect(parseLayout(JSON.stringify(saved))).toEqual(saved);
    });

    it.each(['', 'not json', 'null', '7'])('falls back to the defaults for %j', json => {
        expect(parseLayout(json)).toEqual(DEFAULT_LAYOUT);
    });

    it('replaces only the values that are wrong', () => {
        expect(parseLayout('{"sidebar":9000,"grid":"wide","inspector":300.5,"hidden":{"sidebar":true,"inspector":1},"view":"compare"}'))
            .toEqual({ ...DEFAULT_LAYOUT, inspector: 300.5, hidden: { sidebar: true, inspector: true } });
    });
});
