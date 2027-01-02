import {act, cleanup, renderHook, waitFor} from '@testing-library/react';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {toast} from '../ui/Toast/toast';
import type {Proposal} from '../backend';
import {History} from '../history';
import type {Marks} from '../hooks/useMarks';
import {NO_FILTERS} from '../filters/filtering';
import {useReview} from './useReview';

vi.mock('../../wailsjs/go/app/App');
const events = new Map<string, (data: unknown) => void>();
vi.mock('../../wailsjs/runtime/runtime', () => ({
    EventsOn: (name: string, heard: (data: unknown) => void) => {
        events.set(name, heard);
        return () => {};
    },
}));

const row = (path: string, changes: object = {}) => ({
    path, setFlag: true, flagTo: 'pick', setStars: false, starsTo: 0, flag: 'none', stars: 0,
    reason: '', choice: '', state: 'open', status: 'fits', ...changes,
});
const rows = [row('/s/a.jpg'), row('/s/b.jpg', {status: 'yours', flag: 'reject'})];

const history = new History();
const change = vi.fn<Marks['change']>(async () => []);
const takeIn = vi.fn(async () => {});
const marks = {
    takeIn,
    picked: new Set<string>(), rejected: new Set<string>(), ratings: {}, history, change, allSaved: async () => {},
} as unknown as Marks;
const showPhotos = vi.fn(() => true);
const clearRunFilter = vi.fn();
const undo = vi.fn();
const raws = new Map<string, string>();
const visible = new Set(['/s/a.jpg', '/s/b.jpg', '/s/c.jpg']);

function review() {
    return renderHook(({filterRun}) => useReview({
        dir: '/s', marks, raws, visible, showPhotos, filterRun, clearRunFilter, undo,
    }), {initialProps: {filterRun: NO_FILTERS.run}});
}

async function reviewing() {
    const hook = review();
    await waitFor(() => expect(hook.result.current.open).toHaveLength(1));
    await act(() => hook.result.current.start(7));
    const paths = (showPhotos.mock.calls.at(-1) as unknown as [string[]])[0];
    hook.rerender({filterRun: paths});
    return hook;
}

beforeEach(() => {
    vi.clearAllMocks();
    history.enter('');
    history.enter('/s');
    history.opened();
    vi.mocked(backend.GetOpenProposals).mockResolvedValue([{run: 7}] as never);
    vi.mocked(backend.GetProposal).mockResolvedValue({run: 7, folder: '/s', by: 'Codex', rows} as unknown as Proposal);
    vi.mocked(backend.SetProposalChoices).mockResolvedValue(undefined as never);
    vi.mocked(backend.DismissProposal).mockResolvedValue(undefined as never);
});

afterEach(cleanup);

describe('useReview', () => {
    it('takes a folder with a separator at its end for the same folder', async () => {
        vi.mocked(backend.GetProposal).mockResolvedValue({run: 7, folder: '/s', by: 'Codex', rows} as unknown as Proposal);
        const hook = renderHook(() => useReview({
            dir: '/s/', marks, raws, visible, showPhotos, filterRun: NO_FILTERS.run, clearRunFilter, undo,
        }));
        await waitFor(() => expect(hook.result.current.open).toHaveLength(1));
    });

    it('keeps the run of the bar when a newer one arrives', async () => {
        const hook = review();
        await waitFor(() => expect(hook.result.current.waiting?.run).toBe(7));
        vi.mocked(backend.GetProposal).mockResolvedValue({run: 8, folder: '/s', by: 'Codex', rows} as unknown as Proposal);
        await act(async () => events.get('review:changed')?.({run: 8, folder: '/s'}));
        await waitFor(() => expect(hook.result.current.open).toHaveLength(2));
        expect(hook.result.current.waiting?.run).toBe(7);
    });

    it('reads once more what changed while it was being read', async () => {
        const hook = review();
        await waitFor(() => expect(hook.result.current.open).toHaveLength(1));
        await new Promise(done => setTimeout(done, 400));
        vi.mocked(backend.GetProposal).mockClear();
        let answer: (value: unknown) => void = () => {};
        vi.mocked(backend.GetProposal).mockImplementationOnce(() => new Promise(done => { answer = done as typeof answer; }) as never);
        act(() => events.get('review:changed')?.({run: 7, folder: '/s'}));
        await waitFor(() => expect(backend.GetProposal).toHaveBeenCalledTimes(1));
        act(() => events.get('review:changed')?.({run: 7, folder: '/s'}));
        await act(async () => answer({run: 7, folder: '/s', by: 'Codex', rows}));
        await waitFor(() => expect(backend.GetProposal).toHaveBeenCalledTimes(2));
    });

    it('drops what is suggested about another folder, by its event or by itself', async () => {
        const hook = review();
        await waitFor(() => expect(hook.result.current.open).toHaveLength(1));
        const reads = vi.mocked(backend.GetProposal).mock.calls.length;
        await act(async () => events.get('review:changed')?.({run: 8, folder: '/b'}));
        vi.mocked(backend.GetProposal).mockResolvedValue({run: 9, folder: '/b', by: 'Codex', rows} as unknown as Proposal);
        await act(async () => events.get('agent:proposal')?.({run: 9}));
        await waitFor(() => expect(vi.mocked(backend.GetProposal).mock.calls.length).toBe(reads + 1));
        expect(hook.result.current.open.map(p => p.run)).toEqual([7]);
    });

    it('reads a run no more than twice for a burst of events', async () => {
        const hook = review();
        await waitFor(() => expect(hook.result.current.open).toHaveLength(1));
        // Past the read that opening a folder makes for the marks.
        await new Promise(done => setTimeout(done, 400));
        vi.mocked(backend.GetProposal).mockClear();
        for (let i = 0; i < 10; i++) act(() => events.get('review:changed')?.({run: 7, folder: '/s'}));
        await waitFor(() => expect(backend.GetProposal).toHaveBeenCalledTimes(1));
        for (let i = 0; i < 10; i++) act(() => events.get('review:changed')?.({run: 7, folder: '/s'}));
        await new Promise(done => setTimeout(done, 400));
        expect(backend.GetProposal).toHaveBeenCalledTimes(2);
    });

    it('puts the bar off until more suggestions arrive', async () => {
        const hook = review();
        await waitFor(() => expect(hook.result.current.open).toHaveLength(1));
        act(() => hook.result.current.later());
        expect(hook.result.current.putOff).toBe(true);
        await act(async () => events.get('review:changed')?.({run: 7}));
        expect(hook.result.current.putOff).toBe(false);
    });

    it('shows what an assistant marked itself and says how much a take back left', async () => {
        const hook = review();
        await waitFor(() => expect(events.has('agent:marked')).toBe(true));
        const changes = ['/s/a.jpg', '/s/b.jpg', '/s/c.jpg', '/s/d.jpg'].map(path => ({path, setFlag: true, flagTo: 'pick'}));
        act(() => events.get('agent:marked')?.({run: 8, by: 'Codex', folder: '/other', changes}));
        expect(takeIn).not.toHaveBeenCalled();
        act(() => events.get('agent:marked')?.({run: 9, by: 'Codex', folder: '/s', changes}));
        expect(takeIn).toHaveBeenCalledTimes(1);
        // The assistant takes one of its marks back.
        act(() => events.get('agent:marked')?.({run: 9, by: 'Codex', folder: '/s', changes: [{path: '/s/d.jpg', setFlag: true, flagTo: 'none'}]}));
        act(() => hook.result.current.showApplied(9));
        expect(showPhotos).toHaveBeenLastCalledWith(['/s/a.jpg', '/s/b.jpg', '/s/c.jpg']);
        vi.mocked(backend.UndoAssistantMarks).mockResolvedValue(changes.slice(0, 1) as never);
        const show = vi.spyOn(toast, 'show');
        await act(() => hook.result.current.takeBack(9));
        expect(show).toHaveBeenLastCalledWith(expect.objectContaining({title: 'Took back 1 mark', detail: '2 were changed since and stay.'}));
    });

    it('reviews one run while its filter stays, with the rows that fit accepted', async () => {
        const hook = await reviewing();
        expect(hook.result.current.review).toMatchObject({run: 7, by: 'Codex'});
        expect([hook.result.current.waitingInReview, hook.result.current.acceptedInReview]).toEqual([2, 1]);
        hook.rerender({filterRun: NO_FILTERS.run});
        expect(hook.result.current.review).toBeNull();
    });

    it('keeps what was accepted or left out', async () => {
        const hook = await reviewing();
        act(() => hook.result.current.choose(['/s/b.jpg'], 'accepted'));
        expect(backend.SetProposalChoices).toHaveBeenCalledWith(7, ['/s/b.jpg'], 'accepted');
        expect(hook.result.current.acceptedInReview).toBe(2);
        act(() => hook.result.current.choose(['/s/a.jpg', '/s/other.jpg'], 'left'));
        expect(backend.SetProposalChoices).toHaveBeenLastCalledWith(7, ['/s/a.jpg'], 'left_out');
        expect(hook.result.current.acceptedInReview).toBe(1);
    });

    it('applies the accepted rows as one step of the history', async () => {
        const hook = await reviewing();
        await act(() => hook.result.current.apply(7, 'accepted'));
        expect(change).toHaveBeenCalledWith([expect.objectContaining({path: '/s/a.jpg', flagTo: 'pick', proposal: 7})]);
        expect(clearRunFilter).toHaveBeenCalled();
        expect(history.next('undo')).toMatchObject({kind: 'marks', by: 'Codex'});
        act(() => hook.result.current.undoRun(7));
        expect(undo).toHaveBeenCalled();
    });

    it('does not apply a row that came while the review was open', async () => {
        const hook = await reviewing();
        vi.mocked(backend.GetProposal).mockResolvedValue({run: 7, folder: '/s', by: 'Codex', rows: [...rows, row('/s/c.jpg')]} as unknown as Proposal);
        await act(() => hook.result.current.apply(7, 'accepted'));
        expect(change.mock.calls[0][0].map(c => c.path)).toEqual(['/s/a.jpg']);
    });

    it('does not apply a row whose photo is not on screen', async () => {
        visible.delete('/s/a.jpg');
        const hook = await reviewing();
        expect(hook.result.current.acceptedInReview).toBe(0);
        visible.add('/s/a.jpg');
    });

    it('leaves no step behind for what could not be saved', async () => {
        change.mockResolvedValueOnce(null);
        const hook = await reviewing();
        await act(() => hook.result.current.apply(7, 'fits'));
        expect(history.next('undo')).toBeUndefined();
    });

    it('ends the review with a dismissed run', async () => {
        const hook = await reviewing();
        await act(() => hook.result.current.dismiss(7));
        expect(backend.DismissProposal).toHaveBeenCalledWith(7);
        expect(clearRunFilter).toHaveBeenCalled();
    });
});
