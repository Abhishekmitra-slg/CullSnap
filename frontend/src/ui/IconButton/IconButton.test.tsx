import {cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {IconButton} from './IconButton';

afterEach(cleanup);

describe('IconButton', () => {
    it('is named by its label, shows it as a tooltip and works with the keyboard', async () => {
        const onClick = vi.fn();
        render(<IconButton label="Settings" icon={<svg />} onClick={onClick} />);
        const user = userEvent.setup();

        await user.tab();
        await screen.findByText('Settings');
        await user.keyboard('{Enter}');

        expect(screen.getByRole('button', {name: 'Settings'})).toBe(document.activeElement);
        expect(onClick).toHaveBeenCalledTimes(1);
    });

    it('tells its shortcut to screen readers', () => {
        render(<IconButton label="Settings" icon={<svg />} shortcut="mod+," />);

        expect(screen.getByRole('button', {name: 'Settings'}).getAttribute('aria-keyshortcuts')).toBe('Control+,');
    });

    it('says whether it is pressed', () => {
        render(<IconButton label="Inspector" icon={<svg />} pressed />);

        expect(screen.getByRole('button', {name: 'Inspector'}).getAttribute('aria-pressed')).toBe('true');
    });
});
