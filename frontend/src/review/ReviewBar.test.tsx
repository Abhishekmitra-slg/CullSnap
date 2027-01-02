import {cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {ReviewFoot, ReviewHead} from './ReviewBar';

afterEach(cleanup);

describe('the bars of a review', () => {
    it('says what is reviewed and leaves a row out with Backspace, but not from a text field', async () => {
        const user = userEvent.setup();
        const onLeaveOut = vi.fn();
        render(<><ReviewHead by="Codex" count={85} onLeaveOut={onLeaveOut} onDone={() => {}} /><input aria-label="field" /></>);
        expect(screen.getByText(/^Reviewing/).textContent).toBe('Reviewing 85 suggestions from Codex');
        await user.keyboard('{Backspace}');
        expect(onLeaveOut).toHaveBeenCalledTimes(1);
        await user.type(screen.getByRole('textbox', {name: 'field'}), 'a{Backspace}');
        expect(onLeaveOut).toHaveBeenCalledTimes(1);
    });

    it('applies only when something is accepted', () => {
        render(<ReviewFoot accepted={0} onApply={() => {}} onDismiss={() => {}} />);
        expect(screen.getByRole<HTMLButtonElement>('button', {name: 'Apply 0'}).disabled).toBe(true);
    });
});
