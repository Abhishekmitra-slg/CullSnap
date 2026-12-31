import { expectFocusReturn } from '../focusReturn.testing';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReanalyzeModal } from './ReanalyzeModal';

afterEach(cleanup);

function open() {
    const onConfirm = vi.fn();
    const onClose = vi.fn();
    render(<ReanalyzeModal photoCount={12} onConfirm={onConfirm} onClose={onClose} />);
    return { user: userEvent.setup(), onConfirm, onClose };
}

describe('ReanalyzeModal', () => {
    it('keeps the people unless asked to forget them', async () => {
        const { user, onConfirm } = open();
        expect(screen.getByText(/all 12 photos/)).toBeTruthy();
        expect(screen.getByText('Names, merges and hidden people are kept.')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: 'Analyze again' }));
        expect(onConfirm).toHaveBeenCalledExactlyOnceWith(false);
    });

    it('says what is lost before forgetting the people', async () => {
        const { user, onConfirm } = open();
        await user.click(screen.getByRole('checkbox'));
        expect(screen.getByText(/will be lost/)).toBeTruthy();
        await user.click(screen.getByRole('button', { name: 'Analyze again' }));
        expect(onConfirm).toHaveBeenCalledExactlyOnceWith(true);
    });

    it('does nothing on Enter, which presses Cancel, or on Escape', async () => {
        const { user, onConfirm, onClose } = open();
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Cancel'));
        await user.keyboard('{Enter}');
        await user.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledTimes(2);
        expect(onConfirm).not.toHaveBeenCalled();
    });

    it('gives the focus back', async () => {
        await expectFocusReturn(close => <ReanalyzeModal photoCount={1} onConfirm={close} onClose={close} />, 'Cancel', 'alertdialog');
    });
});
