import {act, cleanup, render, renderHook, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, expect, it, vi} from 'vitest';
import type {ToastMessage} from './toast';
import {ToastRegion} from './ToastRegion';
import {useToast} from './useToast';

afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

const show = (first: ToastMessage | null) => {
    const dismiss = vi.fn();
    render(<ToastRegion />);
    const hook = renderHook((message: ToastMessage | null) => useToast(message, dismiss), {initialProps: first});
    return {dismiss, ...hook};
};

it('follows the message, and dismisses only what the person or the time closed', async () => {
    const {dismiss, rerender} = show({title: 'First'});
    expect(await screen.findByText('First')).toBeTruthy();

    rerender({title: 'Second'});
    expect(await screen.findByText('Second')).toBeTruthy();
    rerender(null);
    expect(dismiss).not.toHaveBeenCalled();

    rerender({title: 'Third', kind: 'error'});
    // Base UI hides the button from screen readers until the toast is focused or pointed at.
    await userEvent.click(await screen.findByLabelText('Dismiss'));
    expect(dismiss).toHaveBeenCalledOnce();
});

it('lets an ordinary message leave by itself, and keeps an error', () => {
    vi.useFakeTimers();
    const {dismiss, rerender} = show({title: 'Saved'});
    act(() => { vi.advanceTimersByTime(5000); });
    expect(dismiss).toHaveBeenCalledOnce();

    rerender({title: 'Not saved', kind: 'error'});
    act(() => { vi.advanceTimersByTime(60_000); });
    expect(dismiss).toHaveBeenCalledOnce();
});
