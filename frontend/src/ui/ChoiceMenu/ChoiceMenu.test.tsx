import {cleanup, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, expect, it, vi} from 'vitest';
import {isShortcutBlocked} from '../../shortcuts';
import {ChoiceMenu} from './ChoiceMenu';

afterEach(cleanup);

async function open() {
    const any = vi.fn();
    const raw = vi.fn();
    const faces = vi.fn();
    render(
        <ChoiceMenu label="Filters" trigger={<button>Filters</button>} groups={[
            {label: 'Type', kind: 'one', choices: [
                {label: 'All', checked: true, onSelect: any},
                {label: 'RAW', count: 3, checked: false, onSelect: raw},
            ]},
            {label: 'Only', kind: 'many', choices: [{label: 'With faces', checked: false, onSelect: faces}]},
        ]} />,
    );
    const user = userEvent.setup();
    await user.tab();
    await user.keyboard('{Enter}');
    const menu = await screen.findByRole('menu');
    await waitFor(() => expect(menu.contains(document.activeElement)).toBe(true));
    return {user, raw, faces};
}

it('says which choice is checked, takes one with the keyboard and closes', async () => {
    const {user, raw} = await open();
    expect(screen.getByRole('menuitemradio', {name: /All/}).getAttribute('aria-checked')).toBe('true');

    await user.keyboard('{ArrowDown}{Enter}');

    expect(raw).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
});

it('stays open for choices of which several can be taken, and keeps keys from the window', async () => {
    const {user, faces} = await open();
    const reached = vi.fn((e: KeyboardEvent) => isShortcutBlocked(e));
    window.addEventListener('keydown', reached);
    await user.keyboard('{End} ');
    window.removeEventListener('keydown', reached);

    expect(faces).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('menu')).toBeDefined();
    expect(reached.mock.results.every(r => r.value === true)).toBe(true);
});
