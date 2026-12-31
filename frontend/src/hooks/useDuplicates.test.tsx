import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { emit, reset } from './fakeRuntime';
import { useDuplicates } from './useDuplicates';
import type { ActivePhoto } from './useActivePhoto';
import type { Folder } from './useFolder';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

const folder = { dir: '/p', photos: [], update: () => {} } as unknown as Folder;
const active = { path: '' } as ActivePhoto;

afterEach(() => {
    cleanup();
    reset();
    vi.useRealTimers();
});

it('estimates the time left from the second report of a phase', () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useDuplicates(folder, active));
    act(() => emit('dedupe-progress', { current: 0, total: 200, message: 'Comparing' }));
    expect(result.current.timeLeft).toBeNull();
    act(() => { vi.advanceTimersByTime(10_000); });
    act(() => emit('dedupe-progress', { current: 20, total: 200, message: 'Comparing' }));

    expect(result.current.timeLeft).toBe('~1m 30s remaining');
});

it('shows a failure as a notice', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(backend.FindDuplicates).mockRejectedValue(new Error('no access'));
    const { result } = renderHook(() => useDuplicates(folder, active));
    await act(async () => { await result.current.find(); });

    expect(result.current.notice).toBe('Finding duplicates failed: Error: no access');
    expect(result.current.isRunning).toBe(false);
});
