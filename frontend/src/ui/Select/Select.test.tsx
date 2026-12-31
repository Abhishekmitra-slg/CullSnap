import {cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, expect, it, vi} from 'vitest';
import {Select} from './Select';

afterEach(cleanup);

const options = [{value: 'dark', label: 'Dark'}, {value: 'light', label: 'Light'}];

it('shows the label of its value, and reports another choice', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    render(<Select label="Theme" options={options} value="dark" onChange={onChange} />);
    const box = screen.getByRole('combobox', {name: 'Theme'});
    expect(box.textContent).toBe('Dark');

    await user.click(box);
    await user.click(await screen.findByRole('option', {name: 'Light'}));

    expect(onChange).toHaveBeenCalledExactlyOnceWith('light');
});
