import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useMarkMakers } from './useMarkMakers';
import { GetMarkMakers } from '../../wailsjs/go/app/App';

vi.mock('../../wailsjs/go/app/App', () => ({ GetMarkMakers: vi.fn() }));
vi.mock('../errorLog', () => ({ reportError: vi.fn() }));

const picked = new Set<string>();
const rejected = new Set<string>();
const ratings = {};

beforeEach(() => {
    vi.useFakeTimers();
    vi.mocked(GetMarkMakers).mockResolvedValue([]);
});

afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.resetAllMocks();
});

it('reads only once the saves have ended, however long they take', async () => {
    let saved = () => {};
    const allSaved = () => new Promise<void>(resolve => { saved = resolve; });
    renderHook(() => useMarkMakers('/s', { picked, rejected, ratings, allSaved }));

    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(GetMarkMakers).not.toHaveBeenCalled();

    await act(async () => saved());
    expect(GetMarkMakers).toHaveBeenCalledWith('/s');
});
