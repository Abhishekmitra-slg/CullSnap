import { useState, type ReactNode } from 'react';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect } from 'vitest';

function Opener({ dialog }: { dialog: (close: () => void) => ReactNode }) {
    const [open, setOpen] = useState(false);
    return (
        <>
            <button onClick={() => setOpen(true)}>Opener</button>
            {open && dialog(() => setOpen(false))}
        </>
    );
}

/** Opens a dialog from a button, closes it with `close`, and expects the focus back on the button. */
export async function expectFocusReturn(dialog: (close: () => void) => ReactNode, close: string, role = 'dialog') {
    const user = userEvent.setup();
    render(<Opener dialog={dialog} />);
    const opener = screen.getByRole('button', { name: 'Opener' });
    await user.click(opener);
    const shown = await screen.findByRole(role);
    await waitFor(() => expect(shown.contains(document.activeElement)).toBe(true));
    await user.click(await screen.findByRole('button', { name: close }));
    await waitFor(() => expect(screen.queryByRole(role)).toBeNull());
    await waitFor(() => expect(document.activeElement).toBe(opener));
}
