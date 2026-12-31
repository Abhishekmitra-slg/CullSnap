import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useWindowWidth } from './useWindowWidth';

afterEach(() => vi.unstubAllGlobals());

// A covered window gets resize events and no animation frames.
it('follows the window without waiting for a frame', () => {
    vi.stubGlobal('requestAnimationFrame', () => 1);
    vi.stubGlobal('innerWidth', 1800);
    const { result } = renderHook(() => useWindowWidth());
    expect(result.current).toBe(1800);
    vi.stubGlobal('innerWidth', 1200);
    act(() => { window.dispatchEvent(new Event('resize')); });
    expect(result.current).toBe(1200);
});
