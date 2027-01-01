import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { ShortcutSheet } from './ShortcutSheet';

afterEach(cleanup);

it('lists the keys and filters them', async () => {
    const user = userEvent.setup();
    render(<ShortcutSheet onClose={vi.fn()} />);
    expect(await screen.findByRole('dialog', { name: 'Keyboard shortcuts' })).toBeTruthy();
    expect(screen.getByText('Reject')).toBeTruthy();

    await user.type(screen.getByRole('searchbox'), 'zoom');
    expect(screen.queryByText('Reject')).toBeNull();
    expect(screen.getByText('Zoom to the next face')).toBeTruthy();

    await user.type(screen.getByRole('searchbox'), 'qqq');
    expect(screen.getByText('No shortcut matches.')).toBeTruthy();
});
