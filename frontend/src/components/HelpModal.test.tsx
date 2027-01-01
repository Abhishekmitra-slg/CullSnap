import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { HelpModal } from './HelpModal';

vi.mock('../../wailsjs/go/app/App', () => ({ GetChangelog: vi.fn(() => Promise.resolve('')) }));

afterEach(cleanup);

describe('HelpModal', () => {
    it('closes with Escape', async () => {
        const onClose = vi.fn();
        render(<HelpModal onClose={onClose} />);

        await userEvent.keyboard('{Escape}');

        expect(onClose).toHaveBeenCalledTimes(1);
    });

    it('has a close button with a name', async () => {
        const onClose = vi.fn();
        render(<HelpModal onClose={onClose} />);

        await userEvent.click(screen.getByRole('button', { name: 'Close' }));

        expect(onClose).toHaveBeenCalledTimes(1);
    });

    it('opens with the topic it is asked for', () => {
        render(<HelpModal initialTab="Shortcuts" onClose={vi.fn()} />);

        expect(screen.getByRole('tab', { name: 'Shortcuts' }).getAttribute('aria-selected')).toBe('true');
    });
});
