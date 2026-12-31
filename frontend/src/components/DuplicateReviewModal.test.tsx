import { expectFocusReturn } from '../focusReturn.testing';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { app } from '../../wailsjs/go/models';
import { DuplicateReviewModal } from './DuplicateReviewModal';

vi.mock('../mediaURL', () => ({ mediaURL: (path: string) => path }));

afterEach(cleanup);

const groups = [
    app.DuplicateGroup.createFrom({
        keep: { files: [{ Path: '/p/IMG_1.HEIC' }], sidecars: ['/p/IMG_1.MOV'] },
        duplicates: [{ files: [{ Path: '/p/IMG_2.HEIC' }], sidecars: ['/p/IMG_2.MOV', '/p/IMG_2.xmp'] }],
    }),
];

const renderModal = (selected: string[], ratings: Record<string, number> = {}) =>
    render(
        <DuplicateReviewModal
            groups={groups}
            selectedPaths={new Set(selected)}
            ratings={ratings}
            note=""
            onConfirm={vi.fn()}
            onCancel={vi.fn()}
        />,
    );

describe('DuplicateReviewModal', () => {
    it('lists the Live Photo video apart from the edit files', () => {
        renderModal([]);
        expect(screen.getByRole('dialog').textContent).toContain('Move Live Photo video: IMG_2.MOV');
        expect(screen.getByRole('dialog').textContent).toContain('Move edits: IMG_2.xmp');
    });

    it('warns when only the video of a photo to move is selected or starred', () => {
        renderModal(['/p/IMG_2.MOV']);
        expect(screen.getByRole('alert').textContent).toContain('1 of the photos to move is selected or starred');
        cleanup();
        renderModal([], { '/p/IMG_2.MOV': 3 });
        expect(screen.getByRole('alert')).toBeTruthy();
    });

    it('does not warn about the video of the photo that is kept', () => {
        renderModal(['/p/IMG_1.MOV']);
        expect(screen.queryByRole('alert')).toBeNull();
    });

    it('is answered with its buttons only, and gives the focus back', async () => {
        await expectFocusReturn(close => (
            <DuplicateReviewModal groups={groups} selectedPaths={new Set()} ratings={{}} note="" onConfirm={close} onCancel={close} />
        ), 'Cancel');
        cleanup();
        const onCancel = vi.fn();
        render(<DuplicateReviewModal groups={groups} selectedPaths={new Set()} ratings={{}} note="" onConfirm={vi.fn()} onCancel={onCancel} />);
        await userEvent.keyboard('{Escape}');
        expect(onCancel).not.toHaveBeenCalled();
    });
});
