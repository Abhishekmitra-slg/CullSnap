import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import type { storage } from '../../wailsjs/go/models';
import { toast } from '../ui/Toast/toast';
import { useHistory, type HistoryOptions } from './useHistory';
import { useMarks, type Flag } from './useMarks';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../ui/Toast/toast', () => ({ toast: { show: vi.fn() } }));

// A stand-in for the database that compares as the real one does.
const flags = new Map<string, Flag>();
const stars = new Map<string, number>();
const flagIn = (path: string) => flags.get(path) ?? 'none';
const starsIn = (path: string) => stars.get(path) ?? 0;
const withFlag = (flag: Flag) => Object.fromEntries([...flags].filter(([, f]) => f === flag).map(([p]) => [p, true]));

beforeEach(() => {
    flags.clear();
    stars.clear();
    vi.mocked(backend.SetPhotoFlags).mockImplementation(async (paths, _, flag) => {
        for (const path of paths) flags.set(path, flag as Flag);
    });
    vi.mocked(backend.SetPhotoRatings).mockImplementation(async (paths, rating) => {
        for (const path of paths) stars.set(path, rating);
    });
    vi.mocked(backend.SetMarks).mockImplementation(async (_, changes: storage.MarkChange[]) => {
        const left: string[] = [];
        for (const c of changes) {
            if (c.setFlag && flagIn(c.path) !== c.flagFrom || c.setStars && starsIn(c.path) !== c.starsFrom) {
                left.push(c.path);
                continue;
            }
            if (c.setFlag) flags.set(c.path, c.flagTo as Flag);
            if (c.setStars) stars.set(c.path, c.starsTo);
        }
        return left;
    });
    vi.mocked(backend.GetSelections).mockImplementation(async () => withFlag('pick'));
    vi.mocked(backend.GetRejected).mockImplementation(async () => Object.keys(withFlag('reject')));
    vi.mocked(backend.GetRatingsForDirectory).mockImplementation(async () => Object.fromEntries(stars));
    vi.mocked(backend.GetExportedStatus).mockResolvedValue({});
});

afterEach(() => {
    cleanup();
    vi.resetAllMocks();
});

const moves = () => ({ rejects: { busy: false, undo: vi.fn(async () => {}) }, similar: { busy: false, undo: vi.fn(async () => {}) } });

async function setup(overrides: Partial<HistoryOptions> = {}) {
    const options: HistoryOptions = {
        count: paths => paths.length, present: () => true, show: vi.fn(), moves: moves(), ...overrides,
    };
    const rendered = renderHook(() => {
        const marks = useMarks('/p');
        return { marks, history: useHistory(marks, options) };
    });
    await act(() => rendered.result.current.marks.restore({ dir: '/p', isStale: () => false, photos: () => [] }));
    const now = () => rendered.result.current;
    return {
        options, now,
        undo: () => act(() => now().history.undo()),
        redo: () => act(() => now().history.redo()),
    };
}

const shownTitles = () => vi.mocked(toast.show).mock.calls.map(([m]) => [m.title, m.detail].filter(Boolean).join(' | '));

describe('useHistory', () => {
    it('takes a mark back, does it again, and says so', async () => {
        const { now, undo, redo, options } = await setup();
        await act(() => now().marks.setFlag(['/p/a.jpg'], 'pick'));

        await undo();
        expect(now().marks.picked.size).toBe(0);
        expect(flagIn('/p/a.jpg')).toBe('none');
        expect(options.show).toHaveBeenCalledWith(['/p/a.jpg']);

        await redo();
        expect([...now().marks.picked]).toEqual(['/p/a.jpg']);
        expect(flagIn('/p/a.jpg')).toBe('pick');
        expect(shownTitles()).toEqual(['Undid: Pick a.jpg', 'Redid: Pick a.jpg']);
    });

    it('gives each file of a step its own marks back', async () => {
        flags.set('/p/a.CR3', 'reject');
        stars.set('/p/a.jpg', 2);
        const { now, undo } = await setup();
        await act(async () => {
            now().marks.asOneStep(() => {
                void now().marks.setFlag(['/p/a.jpg', '/p/a.CR3'], 'pick');
                void now().marks.setRating(['/p/a.jpg', '/p/a.CR3'], 5);
            });
        });

        await undo();
        expect([flagIn('/p/a.jpg'), flagIn('/p/a.CR3')]).toEqual(['none', 'reject']);
        expect([starsIn('/p/a.jpg'), starsIn('/p/a.CR3')]).toEqual([2, 0]);
        expect(now().marks.ratings).toMatchObject({ '/p/a.jpg': 2, '/p/a.CR3': 0 });
        expect(backend.SetMarks).toHaveBeenCalledTimes(1);
    });

    it('leaves a file changed behind the window and reads it again', async () => {
        const { now, undo } = await setup();
        await act(() => now().marks.setRating(['/p/a.jpg', '/p/b.jpg'], 3));
        stars.set('/p/b.jpg', 5); // for example from its .xmp file

        await undo();
        expect(starsIn('/p/b.jpg')).toBe(5);
        expect(now().marks.ratings).toMatchObject({ '/p/b.jpg': 5 });
        expect(starsIn('/p/a.jpg')).toBe(0);
        expect(shownTitles()).toEqual(['Undid: 3 stars on 2 photos | 1 of 2, one was changed elsewhere.']);
    });

    it('leaves out a file that is no longer in the folder', async () => {
        const { now, undo } = await setup({ present: path => path !== '/p/gone.jpg' });
        await act(() => now().marks.setFlag(['/p/a.jpg', '/p/gone.jpg'], 'reject'));

        await undo();
        expect(flagIn('/p/gone.jpg')).toBe('reject');
        expect(flagIn('/p/a.jpg')).toBe('none');
    });

    it('keeps a step whose undo could not be saved', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        const { now, undo } = await setup();
        await act(() => now().marks.setFlag(['/p/a.jpg'], 'pick'));
        vi.mocked(backend.SetMarks).mockRejectedValueOnce(new Error('database is busy'));

        await undo();
        expect([...now().marks.picked]).toEqual(['/p/a.jpg']);
        expect(now().marks.problem).toContain('database is busy');

        await undo();
        expect(now().marks.picked.size).toBe(0);
    });

    it('waits for the save it takes back, and drops one that failed', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        const { now } = await setup();
        await act(() => now().marks.setFlag(['/p/a.jpg'], 'pick'));
        let fail: (reason: Error) => void = () => {};
        vi.mocked(backend.SetPhotoFlags).mockReturnValueOnce(new Promise((_, reject) => { fail = reject; }));
        act(() => { void now().marks.setFlag(['/p/b.jpg'], 'pick'); });

        await act(async () => {
            const undone = now().history.undo();
            fail(new Error('disk full'));
            await undone;
        });
        // b was never saved, so the press takes back a.
        expect(now().marks.picked.size).toBe(0);
        expect(flagIn('/p/a.jpg')).toBe('none');
    });

    it('offers no redo after a new mark', async () => {
        const { now, undo, redo } = await setup();
        await act(() => now().marks.setFlag(['/p/a.jpg'], 'pick'));
        await undo();
        await act(() => now().marks.setFlag(['/p/b.jpg'], 'pick'));
        await redo();
        expect([...now().marks.picked]).toEqual(['/p/b.jpg']);
    });

    it('does nothing while files are moving', async () => {
        const busy = { rejects: { busy: true, undo: vi.fn() }, similar: { busy: false, undo: vi.fn() } };
        const { now, undo } = await setup({ moves: busy });
        await act(() => now().marks.setFlag(['/p/a.jpg'], 'pick'));
        await undo();
        expect(flagIn('/p/a.jpg')).toBe('pick');
    });

    it('never puts back an older batch after the button already put one back', async () => {
        const { now, undo, options } = await setup();
        now().marks.history.recordMove('rejects', 'Move 1 reject');
        now().marks.history.recordMove('rejects', 'Move 2 rejects');

        await act(() => now().history.undoMove('rejects')); // the toast's button
        expect(options.moves.rejects.undo).toHaveBeenCalledTimes(1);
        await act(() => now().marks.setFlag(['/p/a.jpg'], 'pick'));
        await undo(); // the pick
        expect(options.moves.rejects.undo).toHaveBeenCalledTimes(1);
        await undo(); // the older move, which is what is left
        expect(options.moves.rejects.undo).toHaveBeenCalledTimes(2);
        await undo();
        expect(options.moves.rejects.undo).toHaveBeenCalledTimes(2);
    });

    it('leaves screen and database equal after many marks, undos and redos', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        const { now } = await setup();
        const paths = Array.from({ length: 8 }, (_, i) => `/p/${i}.jpg`);
        // Repeatable, so that a failure can be looked at again.
        let seed = 1;
        const random = (n: number) => { seed = (seed * 48271) % 2147483647; return seed % n; };

        await act(async () => {
            for (let i = 0; i < 2000; i++) {
                const some = paths.filter(() => random(4) === 0);
                if (random(20) === 0) vi.mocked(backend.SetMarks).mockRejectedValueOnce(new Error('busy'));
                if (random(20) === 0) stars.set(paths[random(paths.length)], random(6));
                const what = random(4);
                if (what === 0) void now().marks.setFlag(some, (['pick', 'reject', 'none'] as const)[random(3)]);
                else if (what === 1) void now().marks.setRating(some, random(6));
                else if (what === 2) void now().history.undo();
                else void now().history.redo();
                if (random(3) === 0) await new Promise(resolve => setTimeout(resolve));
            }
            await now().history.redo();
            await now().marks.settled(paths);
        });
        await act(() => now().marks.reloadRatings('/p')); // what a comparison of the files brings
        await act(() => new Promise(resolve => setTimeout(resolve, 10)));

        for (const path of paths) {
            expect([path, now().marks.flagOf(path), now().marks.starsOf(path)]).toEqual([path, flagIn(path), starsIn(path)]);
        }
    }, 30000);
});
