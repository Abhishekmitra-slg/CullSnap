import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { model } from '../../wailsjs/go/models';
import { emit, reset } from './fakeRuntime';
import { useFolder, type FolderLoad } from './useFolder';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

const photo = (path: string) => model.Photo.createFrom({ Path: path, ThumbnailPath: '' });

beforeEach(() => {
    vi.mocked(backend.ScanDirectory).mockImplementation(async dir => [photo(`${dir}/a.jpg`)]);
});
afterEach(() => {
    cleanup();
    reset();
});

it('gives no load for a scan that a newer one has replaced', async () => {
    const { result } = renderHook(() => useFolder());
    let first: FolderLoad | null = null;
    let second: FolderLoad | null = null;
    await act(async () => {
        const one = result.current.scan('/one');
        const two = result.current.scan('/two');
        [first, second] = await Promise.all([one, two]);
    });

    expect(first).toBeNull();
    expect(second!.isStale()).toBe(false);
    expect(result.current.photos.map(p => p.Path)).toEqual(['/two/a.jpg']);
});

it('changes the list and the collected photos together', async () => {
    const { result } = renderHook(() => useFolder());
    let load: FolderLoad | null = null;
    await act(async () => { load = await result.current.scan('/one'); });
    act(() => result.current.update(() => []));

    expect(result.current.photos).toEqual([]);
    expect(load!.photos()).toEqual([]);
});

it('stops loading when the scan fails', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(backend.ScanDirectory).mockRejectedValue(new Error('no such folder'));
    const { result } = renderHook(() => useFolder());
    await act(async () => { expect(await result.current.scan('/gone')).toBeNull(); });

    expect(result.current.loading).toBe(false);
});

it('reports that the video tools are missing', () => {
    const { result } = renderHook(() => useFolder());
    act(() => emit('ffmpeg-failed'));

    expect(result.current.videoToolsMissing).toBe(true);
});
