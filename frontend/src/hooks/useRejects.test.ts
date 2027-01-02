import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { GetRejectUndoCount, MoveRejects, PlanRejects, UndoRejectMove } from '../../wailsjs/go/app/App';
import {MoveRejectsResult, RejectPlan} from '../backend';
import { History } from '../history';
import { useRejects } from './useRejects';

vi.mock('../../wailsjs/go/app/App');

const plan = (of: Partial<RejectPlan> = {}) => RejectPlan.createFrom({
    id: 'p1', shots: [{ photo: '/a/1.jpg', files: ['/a/1.jpg', '/a/1.cr3'] }], files: 2, bytes: 5, partnersStay: 0,
    notFound: [], undoCount: 0, ...of,
});

const NONE: string[] = [];

const history = new History();

function setup(leave = NONE) {
    const folder = { dir: '/a', remove: vi.fn(), reload: vi.fn().mockResolvedValue(undefined) };
    const view = renderHook((dir: string) => useRejects({ ...folder, dir }, leave, history), { initialProps: '/a' });
    return { folder, ...view };
}

describe('useRejects', () => {
    beforeEach(() => {
        vi.resetAllMocks();
        vi.mocked(PlanRejects).mockResolvedValue(plan());
    });

    it('offers to put back what an earlier visit moved', async () => {
        vi.mocked(GetRejectUndoCount).mockResolvedValue(3);
        const { result } = setup();
        await waitFor(() => expect(result.current.undoCount).toBe(3));
        expect(PlanRejects).not.toHaveBeenCalled();
    });

    it('moves what the plan on screen lists, and takes it off the list', async () => {
        vi.mocked(MoveRejects).mockResolvedValue(MoveRejectsResult.createFrom({
            moved: [{ originalPath: '/a/1.jpg', movedPath: '/a/CullSnap Rejects/1.jpg' }], skipped: [], errors: [],
        }));
        const { result, folder } = setup();
        await act(async () => result.current.ask());
        await waitFor(() => expect(result.current.asked?.plan.id).toBe('p1'));
        vi.mocked(GetRejectUndoCount).mockResolvedValue(1);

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

    it('keeps offering it while an earlier move is left to undo', async () => {
        vi.mocked(UndoRejectMove).mockResolvedValue({ restored: 1, renamed: [], missing: [], errors: [], cancelled: false } as never);
        vi.mocked(GetRejectUndoCount).mockResolvedValue(2);
        const { result } = setup();
        await act(async () => result.current.undo());
        expect(result.current.undoCount).toBe(2);
    });

    it('does not move the old plan while the one for the partners is on its way', async () => {
        const { result } = setup();
        await act(async () => result.current.ask());
        let arrive: (p: RejectPlan) => void = () => undefined;
        vi.mocked(PlanRejects).mockReturnValue(new Promise(resolve => { arrive = resolve; }));

        await act(async () => result.current.setPartners(true));
        expect(result.current.planning).toBe(true);
        expect(result.current.asked?.partners).toBe(true);
        await act(async () => result.current.confirm());
        expect(MoveRejects).not.toHaveBeenCalled();

        await act(async () => arrive(plan({ id: 'p2' })));
        expect(result.current.planning).toBe(false);
        expect(result.current.asked?.plan.id).toBe('p2');
    });

    it('still says who asked once the partners are switched', async () => {
        const { result } = setup();
        await act(async () => result.current.ask('Claude'));
        await act(async () => result.current.setPartners(true));
        expect(result.current.asked?.askedBy).toBe('Claude');
    });

    it('asks about another folder although an earlier plan never arrives', async () => {
        vi.mocked(PlanRejects).mockReturnValueOnce(new Promise(() => undefined));
        const { result, rerender } = setup();
        await act(async () => result.current.ask());
        await act(async () => rerender('/b'));
        await act(async () => result.current.ask());
        await waitFor(() => expect(result.current.asked?.dir).toBe('/b'));
    });

    it('drops the question when another folder is opened, also on the way back', async () => {
        const { result, rerender } = setup();
        await act(async () => result.current.ask());
        await act(async () => rerender('/b'));
        await act(async () => rerender('/a'));
        expect(result.current.asked).toBeNull();
    });

    it('plans without the files that are to stay', async () => {
        const { result } = setup(['/a/1.cr3']);
        await act(async () => result.current.ask());
        expect(PlanRejects).toHaveBeenCalledWith('/a', false, ['/a/1.cr3']);
    });
});
