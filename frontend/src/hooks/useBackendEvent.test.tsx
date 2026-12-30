import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { emit, reset } from './fakeRuntime';
import { useBackendEvent } from './useBackendEvent';

vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

afterEach(() => {
    cleanup();
    reset();
});

it('removes only its own listener', () => {
    const staying = vi.fn();
    const leaving = vi.fn();
    renderHook(() => useBackendEvent('ping', staying));
    const { unmount } = renderHook(() => useBackendEvent('ping', leaving));
    unmount();
    emit('ping', 1);

    expect(staying).toHaveBeenCalledWith(1);
    expect(leaving).not.toHaveBeenCalled();
});

it('calls the handler of the latest render, once', () => {
    const first = vi.fn();
    const second = vi.fn();
    const { rerender } = renderHook(({ handler }) => useBackendEvent('ping', handler), { initialProps: { handler: first } });
    rerender({ handler: second });
    emit('ping', 2);

    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledOnce();
});
