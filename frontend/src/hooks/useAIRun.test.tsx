import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { emit, reset } from './fakeRuntime';
import { resetJobs } from '../jobsStore';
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
    resetJobs();
});

it('runs until the backend says it is complete, and keeps what was found', async () => {
    const { result } = renderHook(() => useAIRun('/p', vi.fn()));
    await act(async () => result.current.start());
    expect(result.current.analyzingDir).toBe('/p');
    act(() => emit('ai:complete', { scored: 3 }));

    expect(result.current.isAnalyzing).toBe(false);
    expect(result.current.summary).toMatchObject({ scored: 3, undescribed: 0 });
});

it('refuses a second run while one is under way', async () => {
    const { result, rerender } = renderHook(dir => useAIRun(dir, vi.fn()), { initialProps: '/p' });
    await act(async () => result.current.start());
    await act(async () => result.current.start());
    expect(result.current.problem).toBeNull();

    rerender('/other');
    await act(async () => result.current.start());

    expect(backend.RunAIAnalysis).toHaveBeenCalledExactlyOnceWith('/p');
    expect(result.current.problem).toContain('One analysis runs at a time');
});

it('says why an analysis could not start', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(backend.RunAIAnalysis).mockRejectedValue(new Error('AI scoring is off'));
    const { result } = renderHook(() => useAIRun('/p', vi.fn()));
    await act(async () => result.current.start());

    expect(result.current.problem).toContain('AI scoring is off');
    expect(result.current.isAnalyzing).toBe(false);
});

it('clears the results before it analyzes from scratch', async () => {
    const cleared = vi.fn();
    const { result } = renderHook(() => useAIRun('/p', cleared));
    await act(async () => result.current.startFromScratch(true));

    expect(backend.ClearAIData).toHaveBeenCalledWith('/p', true);
    expect(cleared).toHaveBeenCalledOnce();
    expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/p');
});

it('does nothing without a folder', () => {
    const { result } = renderHook(() => useAIRun('', vi.fn()));
    act(() => result.current.start());

    expect(backend.RunAIAnalysis).not.toHaveBeenCalled();
});

it('counts a run that it did not start, such as one continued in Activity', async () => {
    const { result } = renderHook(() => useAIRun('/p', vi.fn()));
    await act(async () => {});
    const job = { id: 1, kind: 'analysis', dir: '/p', done: 0, total: 0, state: 'running', ended: 0 };
    act(() => emit('jobs-changed', [job]));
    expect(result.current.analyzingDir).toBe('/p');
    act(() => result.current.start());
    expect(backend.RunAIAnalysis).not.toHaveBeenCalled();

    act(() => emit('jobs-changed', [{ ...job, state: 'paused', ended: 1 }]));
    expect(result.current.isAnalyzing).toBe(false);
});
