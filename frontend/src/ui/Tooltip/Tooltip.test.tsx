import {cleanup, render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it} from 'vitest';
import {Tooltip} from './Tooltip';

afterEach(cleanup);

describe('Tooltip', () => {
    it('shows on keyboard focus and closes with Escape', async () => {
        render(<Tooltip content="Pick this photo" shortcut="p"><button>Pick</button></Tooltip>);
        const user = userEvent.setup();

        await user.tab();
        await screen.findByText('Pick this photo');
        await user.keyboard('{Escape}');

        await waitFor(() => expect(screen.queryByText('Pick this photo')).toBeNull());
    });
});
