import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { emit, reset } from './fakeRuntime';
import { useModelCheck } from './useModelCheck';

vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

afterEach(() => {
    cleanup();
    reset();
});

it('says how far the check of the model is, and only as long as it takes', () => {
    const { result } = renderHook(() => useModelCheck());
    expect(result.current).toBeNull();
    act(() => emit('vlm:model-check', 0));
    expect(result.current).toBe(0);
    act(() => emit('vlm:model-check', 42));
    expect(result.current).toBe(42);
    act(() => emit('vlm:model-check', 100));
    expect(result.current).toBeNull();
});
