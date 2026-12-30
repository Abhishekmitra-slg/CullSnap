import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { emit, reset } from './fakeRuntime';
import { useAIRun } from './useAIRun';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

beforeEach(() => {
    vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ enabled: true, plugins: [] } as never);
    vi.mocked(backend.RunAIAnalysis).mockResolvedValue(undefined);
    vi.mocked(backend.ClearAIData).mockResolvedValue(undefined);
});
afterEach(() => {
    cleanup();
    reset();
});

it('runs until the backend says it is complete, with a new id each time', async () => {
    const started = vi.fn();
    const { result } = renderHook(() => useAIRun('/p', started, vi.fn()));
    await act(async () => result.current.start());
    expect(result.current.isAnalyzing).toBe(true);
    act(() => emit('ai:complete', {}));
    expect(result.current.isAnalyzing).toBe(false);
    await act(async () => result.current.start());

    expect(result.current.runId).toBe(2);
    expect(started).toHaveBeenCalledTimes(2);
});

it('clears the results before it analyzes from scratch', async () => {
    const cleared = vi.fn();
    const { result } = renderHook(() => useAIRun('/p', vi.fn(), cleared));
    await act(async () => result.current.startFromScratch(true));

    expect(backend.ClearAIData).toHaveBeenCalledWith('/p', true);
    expect(cleared).toHaveBeenCalledOnce();
    expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/p');
});

it('does nothing without a folder', () => {
    const { result } = renderHook(() => useAIRun('', vi.fn(), vi.fn()));
    act(() => result.current.start());

    expect(backend.RunAIAnalysis).not.toHaveBeenCalled();
});
