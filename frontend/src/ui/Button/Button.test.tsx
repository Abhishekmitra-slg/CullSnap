import {cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {Button} from './Button';

afterEach(cleanup);

describe('Button', () => {
    it('works with the mouse and the keyboard', async () => {
        const onClick = vi.fn();
        render(<Button onClick={onClick}>Export</Button>);
        const user = userEvent.setup();

        await user.click(screen.getByRole('button', {name: 'Export'}));
        await user.keyboard('{Enter}');
        await user.keyboard(' ');

        expect(onClick).toHaveBeenCalledTimes(3);
    });

    it('keeps the focus and its name while busy, ignores clicks and says so', async () => {
        const onClick = vi.fn();
        const {rerender} = render(<Button onClick={onClick}>Export</Button>);
        const button = screen.getByRole('button', {name: 'Export'});
        button.focus();

        rerender(<Button onClick={onClick} busy>Export</Button>);
        await userEvent.setup().keyboard('{Enter}');

        expect(onClick).not.toHaveBeenCalled();
        expect(document.activeElement).toBe(button);
        expect(button.getAttribute('aria-busy')).toBe('true');
        expect(screen.getByRole('status').textContent).toBe('Working');
    });
});
