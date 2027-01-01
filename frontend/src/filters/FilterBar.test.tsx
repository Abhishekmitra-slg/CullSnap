import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FilterBar } from './FilterBar';
import type { Counts, Filters } from './filtering';

const counts: Counts = {
    flag: { any: 60, picked: 2, unreviewed: 56, rejected: 0 }, type: { any: 60, raw: 0, jpeg: 60, video: 0 },
    atLeast: [0, 0, 0, 0, 0], exactly: [0, 0, 0, 0, 0], noStars: 60, exported: 0, hasFaces: 0, people: {},
    markedBy: { any: 60, person: 0, assistant: 0, connection: 0 },
};
const none: Filters = { stars: { mode: 'any' }, flag: 'any', type: 'any', exported: false, hasFaces: false, minScore: 0, people: [], run: [], markedBy: 'any' };

const bar = (filters: Filters) => (
    <FilterBar filters={filters} counts={counts} onChange={vi.fn()} onClear={vi.fn()} order="time" onOrder={vi.fn()}
        reading={false} people={[]} pairs onPairs={vi.fn()} />
);

// jsdom has no layout: the bar is 500 wide, and its chips take what the test says.
let needed = 480;
let resized = () => {};

beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class {
        constructor(callback: () => void) { resized = callback; }
        observe() {}
        disconnect() {}
    });
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(500);
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockImplementation(() => needed);
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
});

describe('FilterBar', () => {
    it('measures again when a chip is pressed, and puts them in one menu if they no longer fit', () => {
        needed = 480;
        const { rerender } = render(bar(none));
        act(() => resized());
        expect(screen.queryByRole('button', { name: 'Filters' })).toBeNull();

        needed = 530; // "Clear filters" is there now
        rerender(bar({ ...none, flag: 'picked' }));
        // What fits is what was measured: here the same chips, still too wide.
        rerender(bar({ ...none, flag: 'unreviewed' }));
        expect(screen.getByRole('button', { name: /^Filters/ })).toBeTruthy();

        needed = 480;
        rerender(bar(none));
        expect(screen.queryByRole('button', { name: /^Filters/ })).toBeNull();
    });

    // The observer reports later than the page is laid out.
    it('settles when the bar has shrunk before the observer said so', () => {
        needed = 530;
        const { rerender } = render(bar(none));
        const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(600);
        act(() => resized());
        width.mockReturnValue(500);
        rerender(bar({ ...none, flag: 'picked' }));
        expect(screen.getByRole('button', { name: /^Filters/ })).toBeTruthy();
    });
});
