import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { useMarks } from './useMarks';

vi.mock('../../wailsjs/go/app/App');

afterEach(cleanup);

const load = { dir: '/p', isStale: () => false, photos: () => [] };

it('loads nothing into a folder that was replaced', async () => {
    vi.mocked(backend.GetExportedStatus).mockResolvedValue({ '/p/a.jpg': true });
    const { result } = renderHook(() => useMarks('/q'));
    await act(() => result.current.restore({ ...load, isStale: () => true }));

    expect(result.current.exported.size).toBe(0);
    expect(backend.GetSelections).not.toHaveBeenCalled();
});

it('unpicks exported photos', async () => {
    vi.mocked(backend.GetSelections).mockResolvedValue({ '/p/a.jpg': true, '/p/b.jpg': true });
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.restore(load));
    act(() => result.current.markExported(['/p/a.jpg']));

    expect([...result.current.picked]).toEqual(['/p/b.jpg']);
    expect([...result.current.exported]).toEqual(['/p/a.jpg']);
});

it('clears a rating with the same stars, but sets it as given', async () => {
    vi.mocked(backend.SetPhotoRating).mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.rate('/p/a.jpg', 4));
    await act(() => result.current.setRating('/p/a.jpg', 4));
    expect(result.current.ratings['/p/a.jpg']).toBe(4);
    await act(() => result.current.rate('/p/a.jpg', 4));

    expect(result.current.ratings['/p/a.jpg']).toBe(0);
});
