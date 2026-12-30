import { describe, expect, it } from 'vitest';
import { clampCenter, displaySize, MIDDLE, panCenter, placePhoto } from './zoom';

const view = { width: 1000, height: 500 };

describe('displaySize', () => {
    it.each([
        ['fits a wide photo by its width', { width: 4000, height: 1000 }, false, 1, { width: 1000, height: 250 }],
        ['fits a tall photo by its height', { width: 1000, height: 2000 }, false, 1, { width: 250, height: 500 }],
        ['does not enlarge a small photo', { width: 200, height: 100 }, false, 2, { width: 200, height: 100 }],
        ['draws one pixel per screen pixel', { width: 4000, height: 3000 }, true, 1, { width: 4000, height: 3000 }],
        ['allows for a high-density screen', { width: 4000, height: 3000 }, true, 2, { width: 2000, height: 1500 }],
        ['treats an unknown density as 1', { width: 400, height: 300 }, true, 0, { width: 400, height: 300 }],
    ])('%s', (_name, natural, actualSize, ratio, want) => {
        expect(displaySize(natural, view, actualSize, ratio)).toEqual(want);
    });
});

describe('placePhoto', () => {
    const big = { width: 4000, height: 2000 };

    it.each([
        ['shows the middle', MIDDLE, { left: -1500, top: -750 }],
        ['stops at the top left edge', { x: 0, y: 0 }, { left: 0, top: 0 }],
        ['stops at the bottom right edge', { x: 1, y: 1 }, { left: -3000, top: -1500 }],
        ['puts a point in the middle of the view', { x: 0.25, y: 0.75 }, { left: -500, top: -1250 }],
    ])('%s', (_name, center, want) => {
        expect(placePhoto(big, view, center)).toEqual({ ...want, ...big });
    });

    it('keeps a photo that fits in the middle, whatever the center', () => {
        expect(placePhoto({ width: 200, height: 100 }, view, { x: 1, y: 0 }))
            .toEqual({ left: 400, top: 200, width: 200, height: 100 });
    });
});

describe('panCenter', () => {
    const size = { width: 4000, height: 2000 };

    it('moves away from an edge at once, however far past it the center was', () => {
        expect(panCenter({ x: 0, y: 0 }, 400, 200, size, view)).toEqual({ x: 0.225, y: 0.225 });
    });

    it('does not move past an edge', () => {
        expect(panCenter(MIDDLE, 1e6, -1e6, size, view)).toEqual(clampCenter({ x: 1, y: 0 }, size, view));
    });
});
