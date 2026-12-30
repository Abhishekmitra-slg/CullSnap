import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { model } from '../../wailsjs/go/models';
import { Grid } from './Grid';

// The duplicates section shows the same cards as the grid, whose rows need a
// layout that the test browser doesn't have.
function gridWith(activePhotoPath: string) {
    const photo = model.Photo.createFrom({ Path: '/photos/a.jpg' });
    return (
        <Grid
            photos={[]}
            duplicateGroups={[[photo]]}
            selectedPaths={new Set()}
            exportedPaths={new Set()}
            activePhotoPath={activePhotoPath}
            onPhotoClick={vi.fn()}
            ratings={{}}
            onRatingChange={vi.fn()}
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
