import { act, cleanup, render, renderHook, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
    AnnouncedRatingFiles, CheckRatingFiles, GetRatingFiles, GetRatingsForDirectory, ResolveRatings, SaveOlderRatings, SetPhotoRatings,
    ShownRatingQuestion,
} from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { RatingFilesNotice } from '../components/RatingFilesNotice';
import { emit, reset } from './fakeRuntime';
import { useMarks } from './useMarks';
import { useRatingFiles } from './useRatingFiles';
import { ToastRegion } from '../ui/Toast/ToastRegion';
import { toast } from '../ui/Toast/toast';

vi.mock('../../wailsjs/go/app/App', () => ({
    CheckRatingFiles: vi.fn(async () => {}),
    ShownRatingQuestion: vi.fn(async () => {}),
    AnnouncedRatingFiles: vi.fn(async () => {}),
    GetRatingFiles: vi.fn(),
    ResolveRatings: vi.fn(async () => {}),
    SaveOlderRatings: vi.fn(async () => {}),
    GetRatingsForDirectory: vi.fn(),
    SetPhotoRatings: vi.fn(),
    GetExportedStatus: vi.fn(),
    GetSelections: vi.fn(),
    ToggleSelection: vi.fn(),
}));
vi.mock('../../wailsjs/runtime/runtime', () => import('./fakeRuntime'));

const counts = (some: Partial<app.RatingFiles>) => app.RatingFiles.createFrom(
    { saved: 0, waiting: 0, failed: 0, toDecide: 0, unsaved: 0, photos: {}, announce: false, ...some });

afterEach(() => { cleanup(); reset(); vi.clearAllMocks(); });

const openSettings = vi.fn();

function Harness({ reload }: { reload: (dir: string) => Promise<void> }) {
    return (
        <>
            <RatingFilesNotice files={useRatingFiles('/shoot', reload)} onOpenSettings={openSettings} />
            <ToastRegion />
        </>
    );
}

describe('the message about .xmp files', () => {
    const reload = vi.fn(async () => {});
    beforeEach(() => { reload.mockClear(); });

    it('asks which stars count, then offers to save earlier ratings', async () => {
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ toDecide: 2, unsaved: 1 }));
        render(<Harness reload={reload} />);
        expect(await screen.findByText(/2 photos have other stars in their \.xmp files\. Keeping CullSnap’s stars writes them over/)).toBeTruthy();
        expect(ShownRatingQuestion).toHaveBeenCalledWith('/shoot');

        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ unsaved: 1 }));
        await userEvent.click(screen.getByRole('button', { name: 'Use the files’ stars' }));
        expect(ResolveRatings).toHaveBeenCalledWith('/shoot', true);

        expect(await screen.findByText('1 rating from earlier is only in CullSnap.')).toBeTruthy();
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({}));
        await userEvent.click(screen.getByRole('button', { name: 'Save it beside the photo' }));
        expect(SaveOlderRatings).toHaveBeenCalledWith('/shoot');
        await waitFor(() => expect(screen.queryByText('Star ratings')).toBeNull());
    });

    it('keeps the stars of CullSnap when asked to, and stays dismissed', async () => {
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ toDecide: 1 }));
        render(<Harness reload={reload} />);
        await userEvent.click(await screen.findByRole('button', { name: 'Keep CullSnap’s stars' }));
        expect(ResolveRatings).toHaveBeenCalledWith('/shoot', false);
        await userEvent.click(screen.getByLabelText('Dismiss'));
        expect(screen.queryByText('Star ratings')).toBeNull();
    });

    it('tells once that files are written, with a way to Settings', async () => {
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ announce: true, unsaved: 1 }));
        render(<Harness reload={reload} />);
        expect(await screen.findByText(/CullSnap now also saves star ratings/)).toBeTruthy();
        expect(ShownRatingQuestion).not.toHaveBeenCalled();
        await userEvent.click(screen.getByRole('button', { name: 'Open Settings' }));
        expect(openSettings).toHaveBeenCalled();
        expect(AnnouncedRatingFiles).toHaveBeenCalled();
        expect(screen.getByText('1 rating from earlier is only in CullSnap.')).toBeTruthy();
    });

    it('shows a dismissed question again when it is about other photos', async () => {
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ toDecide: 1, photos: { '/shoot/a.jpg': 'conflict' } }));
        render(<Harness reload={reload} />);
        await userEvent.click(await screen.findByLabelText('Dismiss'));
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ toDecide: 1, photos: { '/shoot/b.jpg': 'conflict' } }));
        act(() => emit('ratings-changed', '/shoot'));
        expect(await screen.findByText(/1 photo has other stars/)).toBeTruthy();
    });

    it('counts as shown only while it is on screen, not while it waits for room', async () => {
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ toDecide: 1, photos: { '/shoot/a.jpg': 'conflict' } }));
        render(<Harness reload={reload} />);
        await waitFor(() => expect(ShownRatingQuestion).toHaveBeenCalledTimes(1));

        let newer: string[] = [];
        act(() => { newer = [1, 2, 3].map(n => toast.show({ title: `Newer ${n}`, duration: 0 })); });
        act(() => emit('ratings-changed', '/shoot'));
        await act(async () => {});
        expect(ShownRatingQuestion).toHaveBeenCalledTimes(1);

        // With room again it is back on screen, with what was read since.
        act(() => toast.close(newer[0]));
        await waitFor(() => expect(ShownRatingQuestion).toHaveBeenCalledTimes(2));

        // About other photos it comes to the front, though the words are the same.
        act(() => { toast.show({ title: 'Newer 4', duration: 0 }); });
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ toDecide: 1, photos: { '/shoot/b.jpg': 'conflict' } }));
        act(() => emit('ratings-changed', '/shoot'));
        await waitFor(() => expect(ShownRatingQuestion).toHaveBeenCalledTimes(3));
        act(() => newer.forEach(id => toast.close(id)));
    });

    it('reads again on an event for this folder only, and checks the files on focus', async () => {
        vi.mocked(GetRatingFiles).mockResolvedValue(counts({}));
        render(<Harness reload={reload} />);
        act(() => emit('ratings-changed', '/elsewhere'));
        expect(reload).not.toHaveBeenCalled();

        vi.mocked(GetRatingFiles).mockResolvedValue(counts({ failed: 1 }));
        act(() => emit('ratings-changed', '/shoot'));
        expect(reload).toHaveBeenCalledWith('/shoot');
        expect(await screen.findByText(/The stars of 1 photo could not be saved/)).toBeTruthy();

        act(() => { window.dispatchEvent(new Event('focus')); });
        expect(CheckRatingFiles).toHaveBeenCalledWith('/shoot');
    });
});

describe('loading ratings again', () => {
    it('never replaces a newer key press with an older answer', async () => {
        let save = () => {};
        vi.mocked(SetPhotoRatings).mockImplementation(() => new Promise<void>(done => { save = done; }));
        vi.mocked(GetRatingsForDirectory).mockResolvedValue({ '/shoot/a.jpg': 5 });
        const { result } = renderHook(() => useMarks('/shoot'));
        act(() => { void result.current.setRating(['/shoot/a.jpg'], 5); });

        let reloaded!: Promise<void>;
        act(() => { reloaded = result.current.reloadRatings('/shoot'); });
        expect(GetRatingsForDirectory).not.toHaveBeenCalled();

        await act(async () => { save(); await reloaded; });
        expect(result.current.ratings).toEqual({ '/shoot/a.jpg': 5 });
    });

    it('reads again when a key was pressed while it read', async () => {
        vi.mocked(SetPhotoRatings).mockResolvedValue(undefined as never);
        let answer: (ratings: Record<string, number>) => void = () => {};
        vi.mocked(GetRatingsForDirectory)
            .mockImplementationOnce(() => new Promise(done => { answer = done; }))
            .mockResolvedValue({ '/shoot/a.jpg': 2 });
        const { result } = renderHook(() => useMarks('/shoot'));

        let reloaded!: Promise<void>;
        await act(async () => { reloaded = result.current.reloadRatings('/shoot'); });
        await act(async () => { await result.current.setRating(['/shoot/a.jpg'], 2); });
        await act(async () => { answer({ '/shoot/a.jpg': 4 }); await reloaded; });
        expect(result.current.ratings).toEqual({ '/shoot/a.jpg': 2 });
    });
});
