import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { Tabs } from './Tabs';

afterEach(cleanup);

function Two() {
    const [value, setValue] = useState('a');
    return (
        <Tabs
            label="Pages"
            value={value}
            onChange={setValue}
            tabs={[
                { value: 'a', label: 'First', content: <input aria-label="kept" /> },
                { value: 'b', label: 'Second', content: 'two' },
            ]}
        />
    );
}

describe('Tabs', () => {
    it('are named, move with the arrow keys and keep what is in a hidden one', async () => {
        const user = userEvent.setup();
        render(<Two />);
        expect(screen.getByRole('tablist', { name: 'Pages' })).toBeTruthy();
        await user.type(screen.getByRole('textbox'), 'x');

        await user.click(screen.getByRole('tab', { name: 'First' }));
        await user.keyboard('{ArrowRight}');

        expect(screen.getByRole('tab', { name: 'Second' }).getAttribute('aria-selected')).toBe('true');
        expect(screen.queryByRole('textbox')).toBeNull();
        await user.keyboard('{ArrowLeft}');
        expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('x');
    });
});
