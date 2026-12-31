import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { model } from '../../wailsjs/go/models';
import { PhotoGrid } from './PhotoGrid';

// The duplicates section shows the same cards as the grid, whose rows need a
// layout that the test browser doesn't have.
function gridWith(activePhotoPath: string) {
    const photo = model.Photo.createFrom({ Path: '/photos/a.jpg' });
    return (
        <PhotoGrid
            photos={[]}
            duplicateGroups={[[photo]]}
            picked={new Set()}
            rejected={new Set()}
            exported={new Set()}
            currentPath={activePhotoPath}
            cellSize={160}
            onPhotoClick={vi.fn()}
            ratings={{}}
            onRate={vi.fn()}
        />
    );
}

const isLoading = () => screen.getByAltText('a.jpg').classList.contains('loading');

describe('thumbnail shimmer', () => {
    beforeEach(() => {
        vi.stubGlobal('ResizeObserver', class {
            observe() {}
            unobserve() {}
            disconnect() {}
        });
    });
    afterEach(() => {
        cleanup();
        vi.unstubAllGlobals();
    });

    it('runs while the picture loads', () => {
        render(gridWith(''));
        expect(isLoading()).toBe(true);
    });

    it('stays off when the photo is opened and left again', () => {
        const { rerender } = render(gridWith(''));
        fireEvent.load(screen.getByAltText('a.jpg'));
        for (const active of ['/photos/a.jpg', '']) {
            rerender(gridWith(active));
            expect(isLoading()).toBe(false);
        }
    });

    it('ends when the picture cannot be shown', () => {
        render(gridWith(''));
        fireEvent.error(screen.getByAltText('a.jpg'));
        expect(isLoading()).toBe(false);
    });
});

describe('cells', () => {
    const photos = ['a.jpg', 'b.jpg', 'c.jpg'].map(name => model.Photo.createFrom({ Path: `/photos/${name}` }));

    beforeEach(() => {
        vi.stubGlobal('ResizeObserver', class {
            observe() {}
            unobserve() {}
            disconnect() {}
        });
        vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(2000);
        vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(800);
    });
    afterEach(() => {
        cleanup();
        vi.restoreAllMocks();
        vi.unstubAllGlobals();
    });

    const grid = (props: Partial<Parameters<typeof PhotoGrid>[0]> = {}) => (
        <PhotoGrid
            photos={photos}
            picked={new Set(['/photos/b.jpg'])}
            rejected={new Set()}
            exported={new Set()}
            ratings={{ '/photos/b.jpg': 4 }}
            currentPath="/photos/b.jpg"
            cellSize={160}
            onPhotoClick={vi.fn()}
            onRate={vi.fn()}
            {...props}
        />
    );

    it('are named with their marks and place, and only the current one is in the Tab order', () => {
        render(grid());
        const cells = screen.getAllByRole('gridcell');

        expect(cells[1].getAttribute('aria-label')).toBe('b.jpg, picked, 4 stars, 2 of 3');
        expect(cells.map(cell => cell.tabIndex)).toEqual([-1, 0, -1]);
    });

    it('show a pick and an export side by side', () => {
        render(grid({ exported: new Set(['/photos/b.jpg']) }));
        const cell = screen.getAllByRole('gridcell')[1];

        expect(cell.getAttribute('aria-label')).toBe('b.jpg, picked, exported, 4 stars, 2 of 3');
        expect(cell.querySelector('[data-mark="pick"]')).not.toBeNull();
        expect(cell.querySelector('[data-mark="exported"]')).not.toBeNull();
    });

    it('move the focus with the current photo, but only from within the grid', () => {
        const { rerender } = render(grid());
        rerender(grid({ currentPath: '/photos/c.jpg' }));
        expect(document.activeElement).toBe(document.body);

        screen.getAllByRole('gridcell')[2].focus();
        rerender(grid({ currentPath: '/photos/a.jpg' }));
        expect(document.activeElement).toBe(screen.getAllByRole('gridcell')[0]);
    });

    it('rate with a click on a star, without choosing the photo', () => {
        const onRate = vi.fn();
        const onPhotoClick = vi.fn();
        render(grid({ onRate, onPhotoClick }));
        fireEvent.click(screen.getAllByRole('gridcell')[1].querySelectorAll('.star')[3]);

        expect(onRate).toHaveBeenCalledWith('/photos/b.jpg', 0);
        expect(onPhotoClick).not.toHaveBeenCalled();
    });

    it('scrolls to the current photo when what is shown changes, not when one is marked', () => {
        const scrollTo = vi.fn();
        Element.prototype.scrollTo = scrollTo;
        const { rerender } = render(grid());
        scrollTo.mockClear();

        rerender(grid({ photos: [...photos], ratings: { '/photos/a.jpg': 2 } }));
        expect(scrollTo).not.toHaveBeenCalled();
        rerender(grid({ photos: photos.slice(1) }));
        expect(scrollTo).toHaveBeenCalled();
        scrollTo.mockClear();
        rerender(grid({ photos, currentPath: '' }));
        expect(scrollTo).toHaveBeenCalled();
    });

    // The calls that a change of the props makes to scroll the list.
    const scrollsFor = (first: Parameters<typeof grid>[0], then: Parameters<typeof grid>[0]) => {
        const scrollTo = vi.fn();
        Element.prototype.scrollTo = scrollTo;
        const { rerender } = render(grid(first));
        scrollTo.mockClear();
        rerender(grid(then));
        return scrollTo;
    };

    it('stays where it is when a Hidden Duplicate becomes current', () => {
        const duplicateGroups = [[model.Photo.createFrom({ Path: '/photos/duplicates/d.jpg' })]];
        const scrollTo = scrollsFor({ duplicateGroups }, { duplicateGroups, currentPath: '/photos/duplicates/d.jpg' });

        expect(scrollTo).not.toHaveBeenCalled();
    });

    it('stays where it is when a scan adds photos at the end', () => {
        const scrollTo = scrollsFor({ photos: photos.slice(0, 2) }, { photos });

        expect(scrollTo).not.toHaveBeenCalled();
    });

    it('brings the current photo into view when it moves within its row', () => {
        const scrollTo = scrollsFor({}, { currentPath: '/photos/c.jpg' });

        expect(scrollTo).toHaveBeenCalled();
    });

    it('keeps the focus on the current photo when the cells are arranged anew', async () => {
        Element.prototype.scrollTo = vi.fn();
        const { rerender } = render(grid());
        screen.getAllByRole('gridcell')[1].focus();
        rerender(grid({ cellSize: 320 }));
        await Promise.resolve();
        rerender(grid({ cellSize: 320 }));

        expect(document.activeElement?.getAttribute('aria-label')).toContain('b.jpg');
    });

    it('leaves the focus alone once it has left the grid', async () => {
        Element.prototype.scrollTo = vi.fn();
        const { rerender } = render(grid());
        const cell = screen.getAllByRole('gridcell')[1];
        cell.focus();
        cell.blur();
        await Promise.resolve();
        rerender(grid({ currentPath: '/photos/c.jpg' }));

        expect(document.activeElement).toBe(document.body);
    });
});
