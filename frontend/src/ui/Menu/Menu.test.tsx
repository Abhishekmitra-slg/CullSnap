import {cleanup, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {isShortcutBlocked} from '../../shortcuts';
import {Menu} from './Menu';

afterEach(cleanup);

async function open() {
    const rename = vi.fn();
    const hide = vi.fn();
    const view = render(
        <Menu label="Person" trigger={<button>Actions</button>} items={[
            {label: 'Rename', onSelect: rename},
            {label: 'Hide', onSelect: hide, danger: true},
        ]} />,
    );
    const user = userEvent.setup();
    await user.tab();
    await user.keyboard('{Enter}');
    const menu = await screen.findByRole('menu');
    await waitFor(() => expect(menu.contains(document.activeElement)).toBe(true));
    return {view, user, rename, hide};
}

describe('Menu', () => {
    it('is worked with the keyboard and gives the focus back', async () => {
        const {user, rename, hide} = await open();

        await user.keyboard('{ArrowDown}{Enter}');

        expect(hide).toHaveBeenCalledTimes(1);
        expect(rename).not.toHaveBeenCalled();
        await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Actions'));
    });

    it('keeps arrows and zoom keys from the photo behind it', async () => {
        const {user} = await open();
        const reached: string[] = [];
        const listen = (event: KeyboardEvent) => {
            if (!isShortcutBlocked(event)) reached.push(event.key);
        };
        // The zoom keys are read in the capture phase, before the menu.
        window.addEventListener('keydown', listen, true);

        await user.keyboard('{ArrowLeft}{ArrowRight}zf{Shift>}{ArrowLeft}{/Shift}');
        window.removeEventListener('keydown', listen, true);

        expect(reached.filter(key => key !== 'Shift')).toEqual([]);
    });

    it('keeps S and 3 from the photo shortcuts while open', async () => {
        const {user} = await open();
        const reached: string[] = [];
        const listen = (event: KeyboardEvent) => {
            if (!isShortcutBlocked(event)) reached.push(event.key);
        };
        window.addEventListener('keydown', listen);

        await user.keyboard('s3');
        window.removeEventListener('keydown', listen);

        expect(reached).toEqual([]);
        expect(document.querySelector('[aria-modal="true"]')).toBeNull();
    });

    it('can be removed while open', async () => {
        const {view} = await open();

        view.unmount();

        expect(screen.queryByRole('menu')).toBeNull();
    });

    it('opens at a point with the first item focused, and asks to be closed', async () => {
        const onClose = vi.fn();
        const select = vi.fn();
        render(<Menu label="Person" at={{x: 10, y: 20}} onClose={onClose} items={[{label: 'Rename', onSelect: select}]} />);
        const item = await screen.findByRole('menuitem', {name: 'Rename'});
        await waitFor(() => expect(document.activeElement).toBe(item));

        await userEvent.setup().keyboard('{Escape}');

        expect(onClose).toHaveBeenCalled();
        expect(select).not.toHaveBeenCalled();
    });
});
