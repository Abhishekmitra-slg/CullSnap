import {cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {ReviewFoot, ReviewHead, WaitingBar} from './ReviewBar';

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

it('says who suggests, and offers to review or dismiss', async () => {
    const onReview = vi.fn();
    const onDismiss = vi.fn();
    render(<WaitingBar onReview={onReview} onDismiss={onDismiss}
        proposal={{turn: 0, run: 3, by: 'Nightly script', picks: 12, rejects: 0, ratings: 0, yours: 0, changed: 0, state: 'open'}} />);
    expect(screen.getByText('Nightly script suggests 12 picks.')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', {name: 'Review'}));
    await userEvent.click(screen.getByRole('button', {name: 'Dismiss'}));
    expect(onReview).toHaveBeenCalled();
    expect(onDismiss).toHaveBeenCalled();
});
