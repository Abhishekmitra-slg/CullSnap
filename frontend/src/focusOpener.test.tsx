import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { AlertDialog } from './ui/AlertDialog/AlertDialog';
import { Dialog } from './ui/Dialog/Dialog';

afterEach(cleanup);

function Opener({ kind }: { kind: 'dialog' | 'question' }) {
    const [open, setOpen] = useState(false);
    const close = () => setOpen(false);
    return (
        <>
            <button onClick={() => setOpen(true)}>Opener</button>
            {open && (kind === 'dialog'
                ? <Dialog title="Shown" onClose={close}>text</Dialog>
                : <AlertDialog title="Sure?" description="text" confirmLabel="Yes" onConfirm={close} onClose={close} />)}
        </>
    );
}

describe('the focus after a click that did not focus, as in WebKit', () => {
    it.each(['dialog', 'question'] as const)('returns to the button when a %s closes', async kind => {
        render(<Opener kind={kind} />);
        const opener = screen.getByRole('button', { name: 'Opener' });
        // fireEvent leaves the focus where it was, as WebKit does.
        fireEvent.pointerDown(opener);
        fireEvent.click(opener);
        const role = kind === 'dialog' ? 'dialog' : 'alertdialog';
        const shown = await screen.findByRole(role);
        await waitFor(() => expect(shown.contains(document.activeElement)).toBe(true));

        await userEvent.keyboard('{Escape}');

        await waitFor(() => expect(screen.queryByRole(role)).toBeNull());
        await waitFor(() => expect(document.activeElement).toBe(opener));
    });
});
