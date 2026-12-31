import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { Slider } from './Slider';

afterEach(cleanup);

function Sized() {
    const [value, setValue] = useState(160);
    return <Slider label="Photo size" min={96} max={320} step={8} value={value} onChange={setValue} />;
}

describe('Slider', () => {
    it('is named and steps with the arrow keys', async () => {
        const user = userEvent.setup();
        render(<Sized />);
        const slider = screen.getByRole('slider', { name: 'Photo size' }) as HTMLInputElement;
        slider.focus();
        await user.keyboard('{ArrowRight}{ArrowRight}{ArrowLeft}');

        expect(slider.getAttribute('aria-valuenow') ?? slider.value).toBe('168');
    });
});
