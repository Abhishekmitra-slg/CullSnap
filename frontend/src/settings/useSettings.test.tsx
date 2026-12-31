import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { useSaveStates, useSettings } from './useSettings';

vi.mock('../../wailsjs/go/app/App');

// A promise that the test settles when it wants to.
function later<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason: unknown) => void;
    const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
    return { promise, resolve, reject };
}

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
    vi.useRealTimers();
    vi.resetAllMocks();
});

describe('answers that arrive late', () => {
    it('keeps a newer “Not saved” when an older save succeeds after it', async () => {
        const { result } = renderHook(() => useSaveStates());
        const older = later<void>();
        await act(async () => {
            void result.current.report('row', () => older.promise);
            await result.current.report('row', () => Promise.reject(new Error('the disk is full')));
        });
        await act(async () => older.resolve());
        act(() => { vi.runAllTimers(); });

        expect(result.current.states.row).toEqual({ kind: 'failed', message: 'the disk is full' });
    });

    it('does not put back the value from before a newer choice', async () => {
        const stored = (maxConnections: number) => app.AppConfig.createFrom({ maxConnections });
        vi.mocked(backend.GetAppConfig).mockResolvedValue(stored(10));
        vi.mocked(backend.SetSetting).mockResolvedValue(undefined);
        const report = async (_: string, change: () => Promise<unknown>) => { await change(); return true; };
        const { result } = renderHook(() => useSettings(report));
        await act(async () => {});

        const old = later<app.AppConfig>();
        vi.mocked(backend.GetAppConfig).mockReturnValueOnce(old.promise as ReturnType<typeof backend.GetAppConfig>);
        await act(async () => { void result.current.save('maxConnections', 20); });
        const newer = later<void>();
        vi.mocked(backend.SetSetting).mockReturnValueOnce(newer.promise as ReturnType<typeof backend.SetSetting>);
        await act(async () => { void result.current.save('maxConnections', 30); });
        await act(async () => old.resolve(stored(20)));

        expect(result.current.config?.maxConnections).toBe(30);
    });
});
