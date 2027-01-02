import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { useMarks } from './useMarks';

vi.mock('../../wailsjs/go/app/App');

afterEach(() => {
    cleanup();
    vi.resetAllMocks();
});

const load = { dir: '/p', isStale: () => false, photos: () => [] };

it('loads nothing into a folder that was replaced', async () => {
    vi.mocked(backend.GetExportedStatus).mockResolvedValue({ '/p/a.jpg': true });
    const { result } = renderHook(() => useMarks('/q'));
    await act(() => result.current.restore({ ...load, isStale: () => true }));

    expect(result.current.exported.size).toBe(0);
    expect(backend.GetSelections).not.toHaveBeenCalled();
});

it('keeps the pick of an exported photo', async () => {
    vi.mocked(backend.GetSelections).mockResolvedValue({ '/p/a.jpg': true, '/p/b.jpg': true });
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.restore(load));
    act(() => result.current.markExported(['/p/a.jpg']));

    expect([...result.current.picked]).toEqual(['/p/a.jpg', '/p/b.jpg']);
    expect([...result.current.exported]).toEqual(['/p/a.jpg']);
});

it('clears a rating with the same stars, but sets it as given', async () => {
    vi.mocked(backend.SetPhotoRatings).mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.rate(['/p/a.jpg'], 4));
    await act(() => result.current.setRating(['/p/a.jpg'], 4));
    expect(result.current.ratings['/p/a.jpg']).toBe(4);
    await act(() => result.current.rate(['/p/a.jpg'], 4));

    expect(result.current.ratings['/p/a.jpg']).toBe(0);
});

it('puts back a rating that could not be saved, and says so', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(backend.GetRatingsForDirectory).mockResolvedValue({ '/p/a.jpg': 2 });
    vi.mocked(backend.SetPhotoRatings).mockRejectedValue(new Error('disk full'));
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.restore(load));
    await act(() => result.current.rate(['/p/a.jpg'], 5));

    expect(result.current.ratings['/p/a.jpg']).toBe(2);
    expect(result.current.problem).toBe('Could not save the rating of a.jpg: Error: disk full');
});

it('takes back only the pick that could not be saved', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    let fail: (reason: Error) => void = () => {};
    vi.mocked(backend.SetPhotoFlags)
        .mockReturnValueOnce(new Promise((_, reject) => { fail = reject; }))
        .mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarks('/p'));
    let first: Promise<void> = Promise.resolve();
    act(() => { first = result.current.togglePick(['/p/a.jpg']); });
    await act(() => result.current.togglePick(['/p/b.jpg']));
    await act(async () => { fail(new Error('database is busy')); await first; });

    expect([...result.current.picked]).toEqual(['/p/b.jpg']);
});

it('keeps both picks when two arrive before the screen is drawn again', async () => {
    vi.mocked(backend.SetPhotoFlags).mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarks('/p'));
    await act(async () => {
        await Promise.all([result.current.togglePick(['/p/a.jpg']), result.current.togglePick(['/p/b.jpg'])]);
    });

    expect(result.current.picked.size).toBe(2);
});

it('keeps a later rating when an earlier save of the same stars fails', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    let fail: (reason: Error) => void = () => {};
    vi.mocked(backend.SetPhotoRatings)
        .mockReturnValueOnce(new Promise((_, reject) => { fail = reject; }))
        .mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarks('/p'));
    let first: Promise<void> = Promise.resolve();
    act(() => { first = result.current.setRating(['/p/a.jpg'], 3); });
    await act(() => result.current.setRating(['/p/a.jpg'], 4));
    await act(() => result.current.setRating(['/p/a.jpg'], 3));
    await act(async () => { fail(new Error('database is busy')); await first; });

    expect(result.current.ratings['/p/a.jpg']).toBe(3);
    expect(result.current.problem).toBeNull();
});

it('shows the last saved rating when the newest save fails before an older one ends', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    let finish: () => void = () => {};
    vi.mocked(backend.SetPhotoRatings)
        .mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve; }))
        .mockRejectedValue(new Error('disk full'));
    const { result } = renderHook(() => useMarks('/p'));
    let first: Promise<void> = Promise.resolve();
    act(() => { first = result.current.setRating(['/p/a.jpg'], 3); });
    await act(() => result.current.setRating(['/p/a.jpg'], 4));
    await act(async () => { finish(); await first; });

    expect(result.current.ratings['/p/a.jpg']).toBe(3);
    expect(result.current.problem).toBe('Could not save the rating of a.jpg: Error: disk full');
});

it('keeps the notice of a failed save when the next folder loads', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(backend.SetPhotoRatings).mockRejectedValue(new Error('disk full'));
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.setRating(['/p/a.jpg'], 4));
    await act(() => result.current.restore({ ...load, dir: '/q' }));

    expect(result.current.problem).not.toBeNull();
});

it('marks many photos with one call, and puts exactly those back when it fails', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(backend.GetSelections).mockResolvedValue({ '/p/a.jpg': true });
    vi.mocked(backend.GetRejected).mockResolvedValue(['/p/b.jpg']);
    vi.mocked(backend.SetPhotoFlags).mockRejectedValue(new Error('disk full'));
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.restore(load));
    let saving: Promise<void> = Promise.resolve();
    act(() => { saving = result.current.togglePick(['/p/a.jpg', '/p/b.jpg', '/p/c.jpg']); });

    expect(backend.SetPhotoFlags).toHaveBeenCalledExactlyOnceWith(['/p/a.jpg', '/p/b.jpg', '/p/c.jpg'], '/p', 'pick');
    expect(result.current.picked.size).toBe(3);
    expect(result.current.rejected.size).toBe(0);
    await act(() => saving);

    expect([...result.current.picked]).toEqual(['/p/a.jpg']);
    expect([...result.current.rejected]).toEqual(['/p/b.jpg']);
    expect(result.current.problem).toBe('Could not save the selection of 3 photos: Error: disk full');
});

it.each([
    ['takes the picks away only if all are picked', ['/p/a.jpg'], 'none'],
    ['picks a mixed set', ['/p/a.jpg', '/p/c.jpg'], 'pick'],
])('%s', async (_name, paths, flag) => {
    vi.mocked(backend.GetSelections).mockResolvedValue({ '/p/a.jpg': true });
    vi.mocked(backend.SetPhotoFlags).mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.restore(load));
    await act(() => result.current.togglePick(paths));

    expect(backend.SetPhotoFlags).toHaveBeenLastCalledWith(paths, '/p', flag);
});

it('clears the stars of many photos only if all have them', async () => {
    vi.mocked(backend.GetRatingsForDirectory).mockResolvedValue({ '/p/a.jpg': 4 });
    vi.mocked(backend.SetPhotoRatings).mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.restore(load));
    await act(() => result.current.rate(['/p/a.jpg', '/p/b.jpg'], 4));
    expect(backend.SetPhotoRatings).toHaveBeenLastCalledWith(['/p/a.jpg', '/p/b.jpg'], 4);
    await act(() => result.current.rate(['/p/a.jpg', '/p/b.jpg'], 4));

    expect(backend.SetPhotoRatings).toHaveBeenLastCalledWith(['/p/a.jpg', '/p/b.jpg'], 0);
});

it('shows and records marks the backend wrote itself', async () => {
    const { result } = renderHook(() => useMarks('/p'));
    await act(() => result.current.restore(load));
    vi.mocked(backend.GetSelections).mockResolvedValue({ '/p/a.jpg': true });

    await act(() => result.current.takeIn([{
        path: '/p/a.jpg', setFlag: true, flagFrom: 'none', flagTo: 'pick', setStars: false, starsFrom: 0, starsTo: 0,
    }], 'Claude', 7));

    expect(result.current.picked.has('/p/a.jpg')).toBe(true);
    expect(result.current.history.next('undo')).toMatchObject({ by: 'Claude', run: 7 });
    expect(backend.SetMarks).not.toHaveBeenCalled();
});
