import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useExportToast } from './useExportToast';

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

it('goes away three seconds after the latest export', () => {
    const { result } = renderHook(() => useExportToast());
    act(() => result.current.announce(1));
    act(() => { vi.advanceTimersByTime(2000); });
    act(() => result.current.announce(1));
    act(() => { vi.advanceTimersByTime(2000); });
    expect(result.current.message).toBe('Exported 1 item');
    act(() => { vi.advanceTimersByTime(1000); });

    expect(result.current.message).toBeNull();
});
