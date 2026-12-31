import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MoveRejects, PlanRejects, UndoRejectMove } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { useRejects } from './useRejects';

vi.mock('../../wailsjs/go/app/App');

const plan = (of: Partial<app.RejectPlan> = {}) => app.RejectPlan.createFrom({
    id: 'p1', shots: [{ photo: '/a/1.jpg', files: ['/a/1.jpg', '/a/1.cr3'] }], files: 2, bytes: 5, partnersStay: 0,
    notFound: [], undoCount: 0, ...of,
});

function setup(rejects = 1) {
    const folder = { dir: '/a', remove: vi.fn(), reload: vi.fn().mockResolvedValue(undefined) };
    const view = renderHook(() => useRejects(folder, '/a', rejects));
    return { folder, ...view };
}

describe('useRejects', () => {
    beforeEach(() => {
        vi.resetAllMocks();
        vi.mocked(PlanRejects).mockResolvedValue(plan());
    });

    it('offers to put back what an earlier visit moved', async () => {
        vi.mocked(PlanRejects).mockResolvedValue(plan({ shots: [], undoCount: 3 }));
        const { result } = setup();
        await waitFor(() => expect(result.current.undoCount).toBe(3));
    });

    it('does not read the disk for a folder without rejects', () => {
        setup(0);
        expect(PlanRejects).not.toHaveBeenCalled();
    });

    it('moves what the plan on screen lists, and takes it off the list', async () => {
        vi.mocked(MoveRejects).mockResolvedValue(app.MoveRejectsResult.createFrom({
            moved: [{ originalPath: '/a/1.jpg', movedPath: '/a/CullSnap Rejects/1.jpg' }], skipped: [], errors: [],
        }));
        const { result, folder } = setup();
        await act(async () => result.current.ask());
        await waitFor(() => expect(result.current.asked?.plan.id).toBe('p1'));

        await act(async () => result.current.confirm());

        expect(MoveRejects).toHaveBeenCalledWith('/a', 'p1');
        expect(folder.remove).toHaveBeenCalledWith(new Set(['/a/1.jpg']));
        expect(result.current.undoCount).toBe(1);
        expect(result.current.movingPaths.size).toBe(0);
    });

    it('reads the folder again after putting them back', async () => {
        vi.mocked(UndoRejectMove).mockResolvedValue({ restored: 1, renamed: [], missing: [], errors: [], cancelled: false } as never);
        const { result, folder } = setup();
        await act(async () => result.current.undo());
        expect(folder.reload).toHaveBeenCalledWith('/a');
    });

    it('moves nothing when the question is closed', async () => {
        const { result } = setup();
        await act(async () => result.current.ask());
        act(() => result.current.cancel());
        expect(result.current.asked).toBeNull();
        expect(MoveRejects).not.toHaveBeenCalled();
    });
});
