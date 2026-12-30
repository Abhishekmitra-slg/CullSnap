import {act, cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import {toast} from './toast';
import {ToastRegion} from './ToastRegion';

beforeEach(() => {
    vi.useFakeTimers();
    render(<ToastRegion />);
});

afterEach(() => {
    act(() => toast.close(undefined as unknown as string));
    act(() => { vi.runOnlyPendingTimers(); });
    cleanup();
    vi.useRealTimers();
});

const after = (ms: number) => act(() => { vi.advanceTimersByTime(ms); });
const shown = (text: string) => screen.queryByText(text) !== null;

describe('toasts', () => {
    it('leave after 5 seconds, but errors stay until closed', () => {
        act(() => {
            toast.show({title: 'Exported 3 photos'});
            toast.show({title: 'Export failed', kind: 'error'});
        });

        after(4900);
        expect(shown('Exported 3 photos')).toBe(true);
        after(200);

        expect(shown('Exported 3 photos')).toBe(false);
        after(60_000);
        expect(shown('Export failed')).toBe(true);

        // Base UI hides the button from screen readers until the toast is focused or pointed at.
        fireEvent.click(screen.getByLabelText('Dismiss'));
        after(0);
        expect(shown('Export failed')).toBe(false);
    });

    it('can be updated and have an action', () => {
        const onClick = vi.fn();
        let id = '';
        act(() => { id = toast.show({title: 'Moving', duration: 0}); });

        act(() => toast.update(id, {title: 'Moved', kind: 'success', action: {label: 'Undo', onClick}}));
        fireEvent.click(screen.getByRole('button', {name: 'Undo'}));

        expect(shown('Moving')).toBe(false);
        expect(onClick).toHaveBeenCalledTimes(1);
    });

    it('show at most three', () => {
        act(() => {
            for (const n of [1, 2, 3, 4]) toast.show({title: `Toast ${n}`, duration: 0});
        });

        const limited = [1, 2, 3, 4].filter(n => screen.getByText(`Toast ${n}`).closest('[data-limited]'));
        expect(limited).toEqual([1]);
    });
    // That their time stops while the window is in the background is tested in a real
    // browser (interface/behaviour.spec.ts): jsdom's window events don't reach the library's check.
});
