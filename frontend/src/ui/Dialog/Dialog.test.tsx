import {useState} from 'react';
import {cleanup, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {isShortcutBlocked} from '../../shortcuts';
import {AlertDialog} from '../AlertDialog/AlertDialog';
import {Dialog, type DialogProps} from './Dialog';

afterEach(cleanup);

function Opener(props: Partial<DialogProps>) {
    const [open, setOpen] = useState(false);
    return (
        <>
            <button onClick={() => setOpen(true)}>Open</button>
            {open && (
                <Dialog title="Settings" onClose={() => setOpen(false)} {...props}>
                    <input aria-label="Name" />
                </Dialog>
            )}
        </>
    );
}

async function open(props: Partial<DialogProps> = {}) {
    const user = userEvent.setup();
    render(<Opener {...props} />);
    await user.click(screen.getByRole('button', {name: 'Open'}));
    const dialog = await screen.findByRole('dialog', {name: 'Settings'});
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
    return {user, dialog};
}

describe('Dialog', () => {
    it('is modal, so that the photo shortcuts are off behind it', async () => {
        const {dialog} = await open();

        expect(dialog.getAttribute('aria-modal')).toBe('true');
        expect(isShortcutBlocked(new KeyboardEvent('keydown', {key: 's'}))).toBe(true);
    });

    it('closes with Escape and gives the focus back', async () => {
        const {user} = await open();

        await user.keyboard('{Escape}');

        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Open'));
    });

    it('keeps the focus inside', async () => {
        const {user, dialog} = await open();

        for (let i = 0; i < 6; i++) {
            await user.tab();
            expect(dialog.contains(document.activeElement) || document.activeElement!.hasAttribute('data-base-ui-focus-guard')).toBe(true);
        }
    });

    it('ignores Escape and clicks outside when it can’t be dismissed', async () => {
        const onClose = vi.fn();
        const {user} = await open({dismissible: false, onClose});

        await user.keyboard('{Escape}');
        await user.click(document.body);

        expect(onClose).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', {name: 'Close'})).toBeNull();
    });

    it('closes only the upper of two dialogs with Escape', async () => {
        const lower = vi.fn();
        const upper = vi.fn();
        render(
            <Dialog title="Lower" onClose={lower}>
                <Dialog title="Upper" onClose={upper} />
            </Dialog>,
        );
        await screen.findByRole('dialog', {name: 'Upper'});

        await userEvent.setup().keyboard('{Escape}');

        expect(upper).toHaveBeenCalledTimes(1);
        expect(lower).not.toHaveBeenCalled();
    });

    it('as an alert, closes with Escape but not with a click outside', async () => {
        const onClose = vi.fn();
        render(<Dialog alert title="Failed" icon={<svg />} onClose={onClose} />);
        await screen.findByRole('alertdialog', {name: 'Failed'});
        const user = userEvent.setup();

        await user.click(document.body);
        expect(onClose).not.toHaveBeenCalled();
        await user.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledTimes(1);
        expect(screen.queryByRole('button', {name: 'Close'})).toBeNull();
    });
});

describe('a dialog that an assistant asked for', () => {
    it('says so and arms no button', async () => {
        render(<Dialog title="Export" askedBy="Claude" onClose={() => {}} footer={<button type="button">Export</button>}>x</Dialog>);
        expect(screen.getByText('Claude asked for this.')).toBeTruthy();
        await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('dialog')));
    });

    it('says so on a question, which starts on Cancel', async () => {
        render(<AlertDialog title="Move?" description="x" askedBy="Claude" confirmLabel="Move" onConfirm={() => {}} onClose={() => {}} />);
        expect(screen.getByText('Claude asked for this.')).toBeTruthy();
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Cancel'));
    });
});
