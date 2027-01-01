import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { reset } from './fakeRuntime';
import { History } from '../history';
import { useDuplicates } from './useDuplicates';
import type { ActivePhoto } from './useActivePhoto';
import type { Folder } from './useFolder';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

const folder = { dir: '/p', photos: [], update: () => {} } as unknown as Folder;
const found = { uniquePhotos: [], duplicateGroups: [{ duplicates: [] }], notCompared: 0 };
const active = { path: '' } as ActivePhoto;
const history = new History();

afterEach(() => {
    cleanup();
    reset();
});

it('shows a failure as a notice', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(backend.FindDuplicates).mockRejectedValue(new Error('no access'));
    const { result } = renderHook(() => useDuplicates(folder, active, history));
    await act(async () => { await result.current.find(); });

    expect(result.current.notice).toBe('Finding duplicates failed: Error: no access');
    expect(result.current.isRunning).toBe(false);
});

it('keeps what was found in a folder that is no longer open until it is opened again', async () => {
    let finish: (result: unknown) => void = () => {};
    vi.mocked(backend.FindDuplicates).mockReturnValue(new Promise(resolve => { finish = resolve; }) as never);
    const { result, rerender } = renderHook(current => useDuplicates(current, active, history), { initialProps: folder });
    let search: Promise<void> | undefined;
    act(() => { search = result.current.find(); });

    rerender({ ...folder, dir: '/other' });
    await act(async () => { finish(found); await search; });

    expect(result.current.plan).toBeNull();
    expect(result.current.waiting).toEqual({ dir: '/p', groups: 1 });

    rerender(folder);
    // Reading the folder again must not wipe what waits for it.
    await act(() => result.current.restore({ dir: '/p', isStale: () => false, photos: () => [] }));

    expect(result.current.plan).toHaveLength(1);
    expect(result.current.waiting).toBeNull();
});
