import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { model } from '../../wailsjs/go/models';
import type { FolderLoad } from './useFolder';
import { usePhotoDates } from './usePhotoDates';

vi.mock('../../wailsjs/go/app/App');

const info = (path: string) => ({ path, takenAt: '2026-05-01T09:00:00.000' }) as never;
const load = (extra: Partial<FolderLoad> = {}): FolderLoad => ({
    dir: '/a',
    isStale: () => false,
    photos: () => [model.Photo.createFrom({ Path: '/a/1.jpg' }), model.Photo.createFrom({ Path: '/a/2.mov', IsVideo: true })],
    ...extra,
});

beforeEach(() => {
    vi.mocked(backend.ReadPhotoInfo).mockResolvedValue(undefined);
});
afterEach(() => {
    cleanup();
    vi.resetAllMocks();
});

it('gives the stored times at once and waits for no video', async () => {
    vi.mocked(backend.GetPhotoInfo).mockResolvedValue([info('/a/1.jpg')]);
    const { result } = renderHook(() => usePhotoDates());
    let missing = true;
    await act(async () => { missing = await result.current.stored(load()); });

    expect(missing).toBe(false);
    expect(result.current.takenAt?.size).toBe(1);
    expect(result.current.reading).toBe(false);
});

it('gives out nothing until the missing times are read', async () => {
    vi.mocked(backend.GetPhotoInfo).mockResolvedValue([]);
    const { result } = renderHook(() => usePhotoDates());
    await act(async () => { await result.current.stored(load()); });
    expect(result.current.takenAt).toBeNull();
    expect(result.current.reading).toBe(true);

    vi.mocked(backend.GetPhotoInfo).mockResolvedValue([info('/a/1.jpg')]);
    await act(() => result.current.read(load()));
    expect(result.current.takenAt?.size).toBe(1);
    expect(result.current.reading).toBe(false);
});

it('stops waiting when the times can\'t be had', async () => {
    vi.mocked(backend.LogFrontendError).mockResolvedValue(undefined);
    vi.mocked(backend.GetPhotoInfo).mockRejectedValue(new Error('no'));
    vi.mocked(backend.ReadPhotoInfo).mockRejectedValue(new Error('no'));
    const { result } = renderHook(() => usePhotoDates());
    await act(async () => { await result.current.stored(load()); });
    await act(() => result.current.read(load()));

    expect(result.current.takenAt?.size).toBe(0);
    expect(result.current.reading).toBe(false);
    expect(backend.LogFrontendError).toHaveBeenCalledWith('reading capture times', 'Error: no', expect.anything());
});

it('keeps the times of a folder that was left out of the newer one', async () => {
    vi.mocked(backend.GetPhotoInfo).mockResolvedValue([info('/a/1.jpg')]);
    const { result } = renderHook(() => usePhotoDates());
    await act(async () => { await result.current.stored(load({ dir: '/b' })); });
    await act(() => result.current.read(load({ isStale: () => true })));

    expect(result.current.dir).toBe('/b');
});
