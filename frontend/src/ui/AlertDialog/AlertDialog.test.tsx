import {cleanup, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {AlertDialog} from './AlertDialog';

afterEach(cleanup);

async function open() {
    const onConfirm = vi.fn();
    const onClose = vi.fn();
    render(
        <AlertDialog title="Move 3 files?" description="They go to a subfolder." confirmLabel="Move"
            onConfirm={onConfirm} onClose={onClose} />,
    );
    await screen.findByRole('alertdialog', {name: 'Move 3 files?'});
    await waitFor(() => expect(document.activeElement?.textContent).toBe('Cancel'));
    return {onConfirm, onClose, user: userEvent.setup()};
}

describe('AlertDialog', () => {
    it('does not confirm with Enter alone', async () => {
        const {user, onConfirm, onClose} = await open();

        await user.keyboard('{Enter}');

        expect(onClose).toHaveBeenCalled();
        expect(onConfirm).not.toHaveBeenCalled();
    });

    it('cancels with Escape and ignores a click outside', async () => {
        const {user, onClose} = await open();

        await user.click(document.body);
        expect(onClose).not.toHaveBeenCalled();

        await user.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalled();
    });

    it('confirms with its button', async () => {
        const {user, onConfirm} = await open();

        await user.click(screen.getByRole('button', {name: 'Move'}));

        expect(onConfirm).toHaveBeenCalledTimes(1);
    });

    it('can offer several ways to say yes, and an option', async () => {
        const other = vi.fn();
        render(
            <AlertDialog title="Merge?" description="One name stays." confirmLabel="As Mia" onConfirm={vi.fn()}
                moreChoices={[{label: 'As Noah', onConfirm: other}]} onClose={vi.fn()}>
                <input type="checkbox" aria-label="Also this" />
            </AlertDialog>,
        );

        await userEvent.setup().click(await screen.findByRole('button', {name: 'As Noah'}));

        expect(other).toHaveBeenCalledTimes(1);
        expect(screen.getByRole('checkbox', {name: 'Also this'})).toBeTruthy();
    });
});
