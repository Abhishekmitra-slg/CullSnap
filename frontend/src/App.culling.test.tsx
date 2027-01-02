/**
 * Pins what the main screen does, so that splitting App.tsx can't change it unnoticed.
 */
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../wailsjs/go/app/App';
import {DedupStatus, DedupeResult, MoveDuplicatesResult, MoveRejectsResult, Photo, RejectPlan, SimilarGroup, UndoDuplicatesResult} from './backend';
import App from './App';
import { resetProgramRequests } from './connect/requestsStore';
import { emit, reset } from './hooks/fakeRuntime';

vi.mock('../wailsjs/go/app/App');
vi.mock('../wailsjs/runtime/runtime', () => import('./hooks/fakeRuntime'));

const photo = (name: string, extra: Record<string, unknown> = {}) =>
    Photo.createFrom({ Path: `/photos/${name}`, ThumbnailPath: '', TrimStart: 0, TrimEnd: 0, ...extra });
// Six photos in the grid of four columns, which the 800 px of jsdom give.
const names = ['a.jpg', 'b.jpg', 'c.jpg', 'd.jpg', 'e.jpg', 'f.jpg'];

beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        unobserve() {}
        disconnect() {}
    });
    // jsdom has no layout. The grid only draws the rows that fit its size.
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(2000);
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(800);
    Element.prototype.scrollIntoView = () => {};
    // jsdom drives its animation frames with a timer. One asked for while a test fakes
    // the timers never comes, and neither does any later one.
    vi.stubGlobal('requestAnimationFrame', (callback: () => void) => window.setTimeout(callback, 0));
    vi.stubGlobal('cancelAnimationFrame', (id: number) => window.clearTimeout(id));
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockResolvedValue(undefined);
    vi.mocked(backend.SelectDirectory).mockResolvedValue('/photos');
    vi.mocked(backend.GetLayout).mockResolvedValue('{"cell":160}');
    vi.mocked(backend.ScanDirectory).mockResolvedValue(names.map(name => photo(name)));
});

afterEach(() => {
    cleanup();
    reset();
    resetProgramRequests();
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
});

const press = (key: string, init: KeyboardEventInit = {}) => fireEvent.keyDown(window, { key, ...init });
const send = (event: string, data?: unknown) => act(() => emit(event, data));
const grid = () => document.querySelector<HTMLElement>('.grid-panel')!;
const cards = () => Array.from(grid().querySelectorAll<HTMLElement>(':scope > div:first-child .thumbnail-card'));
const shown = () => cards().map(card => card.querySelector('img')!.alt);
const highlighted = () => cards().find(card => card.classList.contains('active'))?.querySelector('img')!.alt;
const inViewer = () => document.querySelector<HTMLImageElement>('.viewer-panel img')?.alt;

async function openFolder() {
    const user = userEvent.setup();
    render(<App />);
    await user.click(screen.getByRole('button', { name: /open folder/i }));
    await waitFor(() => expect(backend.PreloadThumbnailsForPhotos).toHaveBeenCalled());
    await act(async () => {});
    return user;
}

describe('arrow keys', () => {
    it('move by one photo and by one row, and stop at both ends', async () => {
        await openFolder();
        const steps: [string, string][] = [
            ['ArrowLeft', 'a.jpg'],
            ['ArrowUp', 'a.jpg'],
            ['ArrowRight', 'b.jpg'],
            ['ArrowDown', 'f.jpg'],
            ['ArrowRight', 'f.jpg'],
            ['ArrowDown', 'f.jpg'],
            ['ArrowUp', 'b.jpg'],
            ['ArrowLeft', 'a.jpg'],
            ['ArrowDown', 'e.jpg'],
            ['ArrowDown', 'f.jpg'], // the last row is short
        ];
        for (const [key, expected] of steps) {
            press(key);
            expect(highlighted(), `after ${key}`).toBe(expected);
        }
    });

    it('move the highlight and the viewer at once', async () => {
        await openFolder();
        vi.useFakeTimers();
        press('ArrowRight');
        expect(highlighted()).toBe('b.jpg');
        expect(inViewer()).toBe('b.jpg');
    });
});

describe('rating', () => {
    it('is cleared by the same star again', async () => {
        await openFolder();
        press('3');
        press('3');

        expect(vi.mocked(backend.SetPhotoRatings).mock.calls).toEqual([[['/photos/a.jpg'], 3], [['/photos/a.jpg'], 0]]);
    });
});

describe('advance after marking', () => {
    it('moves on only when asked to, and not after a mark is taken away', async () => {
        await openFolder();
        press('x');
        expect(highlighted()).toBe('a.jpg');
        press('#', { shiftKey: true, code: 'Digit3' });
        expect(highlighted()).toBe('b.jpg');
        press('P', { shiftKey: true });
        expect(highlighted()).toBe('c.jpg');
        press('ArrowLeft');
        press('P', { shiftKey: true }); // takes the pick of b.jpg away
        expect(highlighted()).toBe('b.jpg');
    });

    it('moves on after each mark once it is switched on', async () => {
        vi.mocked(backend.GetLayout).mockResolvedValue('{"cell":160,"advance":true}');
        await openFolder();
        press('p');
        expect(highlighted()).toBe('b.jpg');
        press('x');
        expect(highlighted()).toBe('c.jpg');
        press('u');
        expect(highlighted()).toBe('c.jpg');
    });

    it('takes the reject away with the pressed button', async () => {
        const user = await openFolder();
        press('x');
        await user.click(screen.getByRole('button', { name: 'Reject X' }));
        expect(vi.mocked(backend.SetPhotoFlags).mock.calls.at(-1)?.[2]).toBe('none');
    });

    it('stays when several photos are selected', async () => {
        vi.mocked(backend.GetLayout).mockResolvedValue('{"cell":160,"advance":true}');
        await openFolder();
        press('ArrowRight', { shiftKey: true });
        press('x');
        expect(highlighted()).toBe('b.jpg');
    });
});

describe('a newly opened folder', () => {
    const later = (name: string, minute: number) => ({ path: `/photos/${name}`, takenAt: `2026-05-03T12:0${minute}:00Z`, width: 0, height: 0 });
    // Taken in the reverse of the order of their names.
    const infos = names.map((name, i) => later(name, names.length - i));

    it('is on the first photo shown once the capture times are there', async () => {
        vi.mocked(backend.GetPhotoInfo).mockResolvedValue(infos as never);
        await openFolder();
        await waitFor(() => expect(shown()[0]).toBe('f.jpg'));
        expect(highlighted()).toBe('f.jpg');
    });

    it('stays where the person went before they were', async () => {
        let arrive: (v: unknown) => void = () => {};
        vi.mocked(backend.GetPhotoInfo).mockReturnValue(new Promise(resolve => { arrive = resolve; }) as never);
        await openFolder();
        press('ArrowRight');
        await act(async () => arrive(infos));
        expect(shown()[0]).toBe('f.jpg');
        expect(highlighted()).toBe('b.jpg');
    });
});

describe('filmstrip', () => {
    it('takes the place of the grid, and keys and marks work in it', async () => {
        vi.mocked(backend.GetLayout).mockResolvedValue('{"cell":160,"strip":true}');
        await openFolder();
        expect(document.querySelector('.grid-panel')).toBeNull();
        expect(screen.getByRole('grid', { name: 'Photos' })).toBeTruthy();
        press('ArrowDown'); // one row, so one photo
        expect(inViewer()).toBe('b.jpg');
        press('x');
        expect(vi.mocked(backend.SetPhotoFlags).mock.calls.at(-1)?.[0]).toEqual(['/photos/b.jpg']);
    });

    it('keeps the focus on the current photo, so that Space does not go back', async () => {
        vi.mocked(backend.GetLayout).mockResolvedValue('{"cell":160,"strip":true}');
        const user = await openFolder();
        await user.click(document.querySelector<HTMLElement>('[data-index="0"]')!);
        press('ArrowRight');
        press('ArrowRight');
        await waitFor(() => expect(document.activeElement?.getAttribute('data-index')).toBe('2'));
        fireEvent.keyDown(document.activeElement!, { key: ' ' });
        expect(inViewer()).toBe('c.jpg');
        press('x');
        expect(vi.mocked(backend.SetPhotoFlags).mock.calls.at(-1)?.[0]).toEqual(['/photos/c.jpg']);
    });

    it('is chosen below the photo, and the background by a right click on it', async () => {
        const user = await openFolder();
        fireEvent.contextMenu(document.querySelector('.viewer-image-container')!);
        await user.click(await screen.findByRole('menuitemcheckbox', { name: 'White' }));
        expect(document.querySelector('[data-canvas]')?.getAttribute('data-canvas')).toBe('white');
        await user.click(screen.getByRole('button', { name: 'Marking options' }));
        await user.click(await screen.findByRole('menuitemcheckbox', { name: 'Filmstrip instead of the grid' }));
        await waitFor(() => expect(document.querySelector('.grid-panel')).toBeNull());
    });
});

describe('similar shots', () => {
    const groups = (...names: string[]) => [{
        shots: names.map((name, i) => ({ keep: i === 1, files: [photo(name)], sidecars: [] })),
    }] as unknown as SimilarGroup[];

    it('are one cell, which its count opens and closes', async () => {
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue(groups('b.jpg', 'c.jpg', 'd.jpg'));
        const user = await openFolder();
        expect(shown()).toEqual(['a.jpg', 'c.jpg', 'e.jpg', 'f.jpg']);
        press('ArrowRight');
        await user.click(screen.getByRole('button', { name: 'Show the stack of 3' }));
        expect(shown()).toEqual(['a.jpg', 'b.jpg', 'c.jpg', 'd.jpg', 'e.jpg', 'f.jpg']);
        press('ArrowRight'); // on d
        await user.click(screen.getByRole('button', { name: 'Close the stack of 3' }));
        expect(shown()).toEqual(['a.jpg', 'c.jpg', 'e.jpg', 'f.jpg']);
        expect(highlighted()).toBe('c.jpg');
        await user.click(screen.getByRole('button', { name: 'Show the stack of 3' }));
        expect(shown()).toHaveLength(6);
    });

    it('are compared by Enter on their cell, where K keeps and Escape goes back', async () => {
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue(groups('b.jpg', 'c.jpg', 'd.jpg'));
        await openFolder();
        press('ArrowRight');
        press('Enter');
        expect(screen.getByText('Group 1 of 1')).toBeTruthy();
        // The photo that stays has the focus; the only one cannot be given up.
        expect(screen.getByRole('group', { name: 'c.jpg, kept' }).getAttribute('aria-current')).toBe('true');
        press('k');
        expect(await screen.findByText('One photo of a group has to stay')).toBeTruthy();
        expect(backend.SetSimilarKeep).not.toHaveBeenCalled();
        press('ArrowRight');
        await act(async () => { press('k'); });
        expect(backend.SetSimilarKeep).toHaveBeenCalledWith('/photos', '/photos/d.jpg', true);
        press('Escape');
        expect(screen.queryByRole('region', { name: 'Compare' })).toBeNull();
        expect(shown()).toEqual(['a.jpg', 'c.jpg', 'e.jpg', 'f.jpg']);
    });

    it('are gone through with N, and a pick or a reject is not moved', async () => {
        const shots = (...files: string[]) => groups(...files)[0];
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue([shots('a.jpg', 'b.jpg', 'c.jpg'), shots('d.jpg', 'e.jpg')]);
        await openFolder();
        const sources = within(screen.getByRole('navigation', { name: 'Sources' }));
        fireEvent.click(sources.getByRole('button', { name: /^Similar shots/ }));
        // b and e stay; a, c and d would go.
        expect(screen.getByRole('button', { name: 'Move 3 similar shots…' })).toBeTruthy();
        press('ArrowLeft');
        press('x');
        expect(await screen.findByRole('button', { name: 'Move 2 similar shots…' })).toBeTruthy();
        press('n');
        expect(screen.getByText('Group 2 of 2')).toBeTruthy();
        press('n');
        expect(screen.getByText('Group 2 of 2')).toBeTruthy();
        press('N', { shiftKey: true });
        expect(screen.getByText('Group 1 of 2')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: 'Move 2 similar shots…' }));
        const dialog = await screen.findByRole('dialog', { name: /move 2 similar shots/i });
        expect(dialog.textContent).toContain('1 rejected photo is not moved here');
    });

    it('stay closed when the folder opens, also the one with the first photo', async () => {
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue(groups('a.jpg', 'b.jpg'));
        await openFolder();
        expect(shown()).toEqual(['b.jpg', 'c.jpg', 'd.jpg', 'e.jpg', 'f.jpg']);
        expect(highlighted()).toBe('b.jpg');
        expect(inViewer()).toBe('b.jpg');
    });

    it('open for an undo whose photo a closed one hides, also the first of the list', async () => {
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue(groups('a.jpg', 'b.jpg'));
        const user = await openFolder();
        await user.click(screen.getByRole('button', { name: 'Show the stack of 2' }));
        press('ArrowLeft'); // on a.jpg
        press('x');
        await user.click(screen.getByRole('button', { name: 'Close the stack of 2' }));
        press('ArrowRight'); // away from b.jpg
        expect(highlighted()).toBe('c.jpg');
        press('z', { ctrlKey: true, metaKey: true });
        await waitFor(() => expect(highlighted()).toBe('a.jpg'));
        expect(shown()[0]).toBe('a.jpg');
    });

    it('that arrive late open rather than move the photo the person is on', async () => {
        let arrive: (groups: SimilarGroup[]) => void = () => {};
        vi.mocked(backend.GetSimilarGroups).mockReturnValue(new Promise(resolve => { arrive = resolve; }) as never);
        await openFolder();
        press('ArrowRight');
        press('ArrowLeft'); // back on a.jpg, which its group does not show
        await act(async () => arrive(groups('a.jpg', 'b.jpg')));
        expect(highlighted()).toBe('a.jpg');
        expect(shown()).toHaveLength(6);
    });

    it('are all selected by Select all', async () => {
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue(groups('b.jpg', 'c.jpg', 'd.jpg'));
        await openFolder();
        press('a', { metaKey: true, ctrlKey: true });
        press('x');
        expect(vi.mocked(backend.SetPhotoFlags).mock.calls.at(-1)?.[0]).toHaveLength(6);
        expect(shown()).toHaveLength(6);
    });
});

describe('the open folder read again', () => {
    it('keeps the current photo while its list comes in parts, in the order it had', async () => {
        vi.mocked(backend.GetRecentFolders).mockResolvedValue(['/photos']);
        // Taken in another order than the names: d.jpg is the first one shown.
        const order = ['d', 'a', 'b', 'c', 'e', 'f'];
        vi.mocked(backend.GetPhotoInfo).mockResolvedValue(order.map((n, i) => ({
            path: `/photos/${n}.jpg`, takenAt: `2026-01-01T10:0${i}:00.000`, width: 0, height: 0,
        })) as never);
        const user = await openFolder();
        await waitFor(() => expect(highlighted()).toBe('d.jpg'));

        // A folder of more than one batch: the photos come as events, the page draws
        // between them, and the answer at the end is empty.
        let scanId = '';
        let answer: (photos: never[]) => void = () => {};
        vi.mocked(backend.ScanDirectory).mockImplementation((_, id) => {
            scanId = id;
            return new Promise(resolve => { answer = resolve; });
        });
        await user.click(screen.getByTitle('/photos'));
        for (const part of [names.slice(0, 2), names.slice(2)]) {
            await send('scan-batch', { scanId, photos: part.map(name => photo(name)) });
            await act(() => new Promise(resolve => setTimeout(resolve, 20)));
            expect(highlighted()).toBe('d.jpg');
        }
        await act(async () => answer([]));

        await waitFor(() => expect(highlighted()).toBe('d.jpg'));
        expect(shown()).toEqual(order.map(n => `${n}.jpg`));
    });

    it('goes on to the next photo when the current file is gone', async () => {
        vi.mocked(backend.GetRecentFolders).mockResolvedValue(['/photos']);
        const user = await openFolder();
        await user.keyboard('{ArrowRight}{ArrowRight}');
        expect(highlighted()).toBe('c.jpg');

        vi.mocked(backend.ScanDirectory).mockResolvedValue(names.filter(n => n !== 'c.jpg').map(n => photo(n)));
        await user.click(screen.getByTitle('/photos'));

        await waitFor(() => expect(highlighted()).toBe('d.jpg'));
    });
});

describe('compare', () => {
    const pane = (name: RegExp) => screen.getByRole('group', { name });
    const view = () => screen.queryByRole('region', { name: 'Compare' });

    it('takes the current photo and the next, and Enter picks one and rejects the other in one step', async () => {
        await openFolder();
        press('c');
        expect(view()).toBeTruthy();
        press('ArrowRight');
        expect(pane(/^b\.jpg/).getAttribute('aria-current')).toBe('true');
        press('Enter');
        await waitFor(() => expect(pane(/^a\.jpg, rejected/)).toBeTruthy());
        expect(pane(/^b\.jpg, picked/)).toBeTruthy();
        expect(await screen.findByText('Picked 1, rejected 1')).toBeTruthy();
        press('z', { ctrlKey: true });
        await waitFor(() => expect(screen.queryByRole('group', { name: /rejected|picked/ })).toBeNull());
        press('Escape');
        expect(view()).toBeNull();
        expect(highlighted()).toBe('b.jpg');
    });

    it('offers an Undo that never takes back a later mark', async () => {
        const user = await openFolder();
        press('c');
        press('Enter');
        const undo = await screen.findByRole('button', { name: 'Undo' });
        press('3');
        await user.click(undo);
        expect(await screen.findByText('Not undone')).toBeTruthy();
        expect(pane(/^a\.jpg, picked, 3 stars/)).toBeTruthy();
        expect(pane(/^b\.jpg, rejected/)).toBeTruthy();
    });

    it('marks only the focused photo, also with several selected', async () => {
        await openFolder();
        press('ArrowRight', { shiftKey: true });
        press('ArrowRight', { shiftKey: true });
        press('c');
        press('ArrowLeft');
        press('x');
        await waitFor(() => expect(screen.getAllByRole('group', { name: /rejected/ })).toHaveLength(1));
        expect(screen.getByRole('group', { name: /^b\.jpg, rejected/ })).toBeTruthy();
    });

    it('shows six of more, and swaps the focused place for the next candidate', async () => {
        vi.mocked(backend.ScanDirectory).mockResolvedValue(['a', 'b', 'c', 'd', 'e', 'f', 'g'].map(n => photo(`${n}.jpg`)));
        await openFolder();
        press('a', { ctrlKey: true });
        press('c');
        expect(screen.getByRole('group', { name: 'Other photos to compare' })).toBeTruthy();
        expect(screen.queryByRole('group', { name: /^g\.jpg/ })).toBeNull();
        press('ArrowDown');
        expect(pane(/^g\.jpg/).getAttribute('aria-current')).toBe('true');
        expect(screen.queryByRole('group', { name: /^a\.jpg/ })).toBeNull();
        press('ArrowUp');
        expect(pane(/^a\.jpg/)).toBeTruthy();
    });

    it('keeps the keys of the grid out of reach', async () => {
        await openFolder();
        press('c');
        press('k', { ctrlKey: true });
        expect(await screen.findByRole('combobox')).toBeTruthy();
        expect(screen.queryByRole('option', { name: /^Pick ?P$/ })).toBeNull();
    });
});

describe('filters and order', () => {
    const scores: Record<string, [number, number]> = {
        'a.jpg': [0.3, 0], 'b.jpg': [0.9, 1], 'c.jpg': [0.6, 0], 'd.jpg': [0.8, 2], 'e.jpg': [0.5, 1],
        // f.jpg was not analyzed.
    };

    async function openScored() {
        vi.mocked(backend.GetAIResults).mockResolvedValue({
            scores: Object.entries(scores).map(([name, [overallScore, faceCount]]) =>
                ({ photoPath: `/photos/${name}`, overallScore, faceCount })),
            clusters: [{ id: 1, label: 'Mia', photoCount: 2, representativePath: '/photos/b.jpg', photoPaths: ['/photos/b.jpg', '/photos/e.jpg'] }],
        } as never);
        return openFolder();
    }

    type User = ReturnType<typeof userEvent.setup>;
    const choose = async (user: User, chip: RegExp, choice: RegExp) => {
        const bar = screen.getByRole('group', { name: 'Filters and order' });
        await user.click(within(bar).getByRole('button', { name: chip }));
        await screen.findByRole('menu');
        const items = Array.from(document.querySelectorAll<HTMLElement>('[role="menuitemradio"], [role="menuitemcheckbox"]'));
        const item = items.find(i => choice.test(i.textContent ?? ''));
        expect(item).toBeDefined();
        await user.click(item!);
        await user.keyboard('{Escape}');
        await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
        (document.activeElement as HTMLElement).blur();
    };
    const byScore = (user: User) => choose(user, /Capture time|AI score/, /^AI score/);

    it('sorts by score, photos without one last', async () => {
        const user = await openScored();
        await byScore(user);
        expect(shown()).toEqual(['b.jpg', 'd.jpg', 'c.jpg', 'e.jpg', 'a.jpg', 'f.jpg']);
    });

    it('keeps the photos of at least the minimum score', async () => {
        const user = await openScored();
        await choose(user, /^More/, /^70 or more/);
        expect(shown()).toEqual(['b.jpg', 'd.jpg']);
        // The current photo was hidden, so the highlight moved on to a shown one.
        expect(highlighted()).toBe('b.jpg');
    });

    it('keeps the photos with faces', async () => {
        const user = await openScored();
        await choose(user, /^More/, /^With faces3/);
        expect(shown()).toEqual(['b.jpg', 'd.jpg', 'e.jpg']);
    });

    it('keeps the photos of a person, also together with the other filters, and clears them', async () => {
        const user = await openScored();
        await user.click(screen.getByRole('button', { name: 'All people' }));
        await user.click(document.querySelector<HTMLElement>('[data-person="1"]')!);
        expect(shown()).toEqual(['b.jpg', 'e.jpg']);

        await byScore(user);
        await choose(user, /^More/, /^70 or more/);
        expect(shown()).toEqual(['b.jpg']);

        await user.click(screen.getByRole('button', { name: 'Clear filters' }));
        expect(shown()).toEqual(['b.jpg', 'd.jpg', 'c.jpg', 'e.jpg', 'a.jpg', 'f.jpg']);
    });

    it('says which filters hide all the photos, and keeps no hidden photo current', async () => {
        const user = await openScored();
        await choose(user, /^Type/, /^RAW/);

        expect(screen.getByText('No photos match: RAW.')).toBeDefined();
        press('p');
        expect(backend.SetPhotoFlags).not.toHaveBeenCalled();
        const panel = document.querySelector<HTMLElement>('.grid-panel')!;
        await user.click(within(panel).getByRole('button', { name: 'Clear filters' }));
        expect(shown()).toEqual(names);
        expect(highlighted()).toBe('a.jpg');
    });

    it('has one state for Picked, in the sidebar and in its chip', async () => {
        const user = await openScored();
        const sidebar = within(screen.getByRole('navigation', { name: 'Sources' }));
        const bar = within(screen.getByRole('group', { name: 'Filters and order' }));
        const entry = (name: RegExp) => sidebar.getByRole('button', { name });
        const chip = () => bar.getByRole('button', { name: /^Picked/ });

        await user.click(entry(/^Picked/));
        expect(chip().getAttribute('aria-pressed')).toBe('true');
        await user.click(chip());
        expect(entry(/^All(?! people)/).getAttribute('aria-current')).toBeTruthy();
        await user.click(chip());
        expect(entry(/^Picked/).getAttribute('aria-current')).toBeTruthy();
        await user.click(entry(/^All(?! people)/));
        expect(chip().getAttribute('aria-pressed')).toBe('false');
        expect(shown()).toEqual(names);
    });

    // However the current photo leaves the screen, the next key must not reach it.
    it('moves off a photo that the filters hide when the folder is read again', async () => {
        const user = await openScored();
        await user.click(within(screen.getByRole('group', { name: 'Filters and order' })).getByRole('button', { name: /^Picked/ }));
        vi.mocked(backend.GetSelections).mockResolvedValue({ '/photos/c.jpg': true });
        await user.click(screen.getByRole('button', { name: /^Add photos/ }));
        await user.click(await screen.findByRole('menuitem', { name: /Folder/ }));
        await waitFor(() => expect(backend.ScanDirectory).toHaveBeenCalledTimes(2));

        await waitFor(() => expect(shown()).toEqual(['c.jpg']));
        await waitFor(() => expect(highlighted()).toBe('c.jpg'));
    });

    it('moves off a photo that another entry leaves out', async () => {
        vi.mocked(backend.GetSelections).mockResolvedValue({ '/photos/c.jpg': true });
        const user = await openScored();
        const sidebar = within(screen.getByRole('navigation', { name: 'Sources' }));
        await user.click(sidebar.getByRole('button', { name: /^Picked/ }));
        expect(highlighted()).toBe('c.jpg');
        await user.click(sidebar.getByRole('button', { name: /^Unreviewed/ }));

        expect(shown()).not.toContain('c.jpg');
        // Nothing of the list before is left, so it starts at the first.
        expect(highlighted()).toBe('a.jpg');
        press('p');
        await waitFor(() => expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/photos/a.jpg'], '/photos', 'pick'));
    });

    it('counts and takes exactly that many stars with the switch, and says one thing when none are left', async () => {
        const user = await openScored();
        press('3');
        await waitFor(() => expect(backend.SetPhotoRatings).toHaveBeenCalled());
        await choose(user, /^Stars/, /^Exactly this many/);
        await choose(user, /^Stars/, /^Exactly 2/);

        expect(screen.getByText('No photos match: exactly 2 stars.')).toBeDefined();
        expect(screen.queryByText('Select a photo to view')).toBeNull();
        await choose(user, /★/, /^Exactly this many/);
        expect(shown()).toEqual(['a.jpg']);
    });

    it('keeps a photo that a mark takes out of the filter until the person moves on', async () => {
        const user = await openScored();
        await choose(user, /^Stars/, /^No stars/);
        press('3');
        await waitFor(() => expect(backend.SetPhotoRatings).toHaveBeenCalled());
        expect(shown()).toEqual(names);
        press('ArrowRight');
        expect(shown()).toEqual(names.slice(1));
    });

    it('sorts by the time a photo was taken, once the times have been read', async () => {
        const times = ['a.jpg', 'b.jpg', 'c.jpg', 'd.jpg', 'e.jpg', 'f.jpg']
            .map((name, i) => ({ path: `/photos/${name}`, takenAt: `2026-09-12T10:0${5 - i}:00.000` }));
        let read = () => {};
        vi.mocked(backend.ReadPhotoInfo).mockReturnValue(new Promise<void>(resolve => { read = resolve; }));
        vi.mocked(backend.GetPhotoInfo).mockResolvedValue([]);
        await openFolder();

        await waitFor(() => expect(screen.getByRole('button', { name: /Reading dates/ })).toBeDefined());
        expect(shown()).toEqual(names);
        vi.mocked(backend.GetPhotoInfo).mockResolvedValue(times as never);
        await act(async () => read());

        await waitFor(() => expect(shown()).toEqual([...names].reverse()));
        // Nothing has been done yet, so the folder stays on its first photo.
        expect(highlighted()).toBe('f.jpg');
    });

    it('lets the arrow keys follow what is shown', async () => {
        const user = await openScored();
        await byScore(user);
        press('ArrowRight'); // from a.jpg, the fifth of the sorted grid
        expect(highlighted()).toBe('f.jpg');
    });
});

describe('duplicates', () => {
    const shot = (name: string) => ({ files: [photo(name)], sidecars: [] });
    const found = DedupeResult.createFrom({
        uniquePhotos: names.map(name => photo(name)),
        duplicateGroups: [{ keep: shot('a.jpg'), duplicates: [shot('b.jpg'), shot('c.jpg')] }],
        notCompared: 0,
    });
    // The first photo is the one that is meant to stay.
    const stored = (...files: string[]) => [SimilarGroup.createFrom({
        shots: files.map((name, i) => ({ keep: i === 0, files: [photo(name)], sidecars: [] })),
    })];
    // The backend lists a group until its photos have been moved. It is read more
    // than once before that, such as after a mark.
    const untilMoved = (groups: SimilarGroup[]) => {
        vi.mocked(backend.MoveDuplicates).mockClear();
        vi.mocked(backend.GetSimilarGroups).mockImplementation(async () =>
            vi.mocked(backend.MoveDuplicates).mock.calls.length ? [] : groups);
    };
    const moved = (...files: string[]) => files.map(name =>
        ({ originalPath: `/photos/${name}`, movedPath: `/photos/duplicates/${name}` }));

    async function find() {
        vi.mocked(backend.FindDuplicates).mockResolvedValue(found);
        const user = await openFolder();
        untilMoved(stored('a.jpg', 'b.jpg', 'c.jpg'));
        await user.click(screen.getByRole('button', { name: /similar shots/i }));
        await user.click(await screen.findByRole('button', { name: /^Move 2 similar shots/ }));
        const dialog = await screen.findByRole('dialog', { name: /move 2 similar shots/i });
        return { user, dialog };
    }

    it('still says after the review opened what could not be compared', async () => {
        vi.mocked(backend.FindDuplicates).mockResolvedValue(DedupeResult.createFrom({ ...found, notCompared: 1 }));
        const user = await openFolder();
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue(stored('a.jpg', 'b.jpg', 'c.jpg'));
        await user.click(screen.getByRole('button', { name: /similar shots/i }));
        await user.click(await screen.findByRole('button', { name: /^Move 2 similar shots/ }));

        const dialog = await screen.findByRole('dialog', { name: /move 2 similar shots/i });
        expect(dialog.textContent).toContain('1 photo could not be compared.');
    });

    it('says which photo of a group the search suggests, and why', async () => {
        const user = await openFolder();
        const [group] = stored('a.jpg', 'b.jpg');
        group.shots[0].reason = 'Sharpest';
        vi.mocked(backend.FindDuplicates).mockResolvedValue(found);
        vi.mocked(backend.GetSimilarGroups).mockResolvedValue([group]);
        await user.click(screen.getByRole('button', { name: /similar shots/i }));

        expect(await screen.findByRole('group', { name: 'a.jpg, suggested: sharpest, kept' })).toBeTruthy();
        expect(screen.getByText('Suggested · Sharpest')).toBeTruthy();
        expect(screen.getByRole('group', { name: 'b.jpg' }).textContent).not.toContain('Suggested');
    });

    it('moves the confirmed photos, the shown one too, and offers to undo', async () => {
        vi.mocked(backend.MoveDuplicates).mockResolvedValue(MoveDuplicatesResult.createFrom(
            { moved: moved('b.jpg', 'c.jpg'), errors: [], cancelled: false }));
        const { user, dialog } = await find();
        fireEvent.click(cards()[1]); // b.jpg, which is about to move
        await user.click(within(dialog).getByRole('button', { name: 'Move 2 similar shots' }));

        expect(backend.MoveDuplicates).toHaveBeenCalledWith('/photos', ['/photos/b.jpg', '/photos/c.jpg']);
        expect(await screen.findByText('Moved 2 of 2 files.')).toBeTruthy();
        // The toast offers to put them back, and so do Cmd+Z and the sidebar.
        expect(screen.getByRole('button', { name: 'Undo' })).toBeTruthy();
        expect(shown()).toEqual(['a.jpg', 'd.jpg', 'e.jpg', 'f.jpg']);
        // The next photo that is still there, not the first one.
        expect(highlighted()).toBe('d.jpg');

        vi.mocked(backend.UndoDuplicateMove).mockResolvedValue(UndoDuplicatesResult.createFrom(
            { restored: 2, renamed: [], missing: [], errors: [], cancelled: false }));
        vi.mocked(backend.ScanDirectory).mockClear();
        await user.click(screen.getByRole('button', { name: 'Undo Last Move' }));

        expect(await screen.findByText('Restored 2 files.')).toBeTruthy();
        expect(backend.ScanDirectory).toHaveBeenCalledWith('/photos', expect.any(String));
        await waitFor(() => expect(shown()).toEqual(names));
    });

    it('offers the duplicates folder where there is no record to undo from', async () => {
        vi.mocked(backend.CheckDedupStatus).mockResolvedValue(DedupStatus.createFrom({
            hasDuplicates: true, duplicateCount: 2, undoCount: 0,
            duplicates: [{ Path: '/photos/duplicates/x.jpg' }, { Path: '/photos/duplicates/y.jpg' }],
        }));
        const user = await openFolder();

        expect(await screen.findByText('2 photos are in the folder “duplicates”')).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Undo Last Move' })).toBeNull();
        await user.click(screen.getByRole('button', { name: 'Show duplicates folder' }));
        expect(backend.OpenFolderInFinder).toHaveBeenCalledWith('/photos/duplicates');
    });

    it('takes the photos out of reach while they move, and can\'t export them meanwhile', async () => {
        let finish: (result: unknown) => void = () => {};
        vi.mocked(backend.MoveDuplicates).mockReturnValue(new Promise(resolve => { finish = resolve; }) as never);
        const { user, dialog } = await find();
        fireEvent.click(cards()[1]); // b.jpg, which is about to move
        press('p');
        await user.click(within(dialog).getByRole('button', { name: 'Move 2 similar shots' }));

        expect(shown()).toEqual(['a.jpg', 'd.jpg', 'e.jpg', 'f.jpg']);
        expect(highlighted()).toBe('d.jpg');
        expect(screen.getByRole<HTMLButtonElement>('button', { name: /^Export/ }).disabled).toBe(true);

        await act(async () => finish(MoveDuplicatesResult.createFrom(
            { moved: moved('b.jpg'), errors: ['c.jpg: busy'], cancelled: false })));
        // What could not be moved is back.
        expect(shown()).toEqual(['a.jpg', 'c.jpg', 'd.jpg', 'e.jpg', 'f.jpg']);
    });

    it('moves on from a photo that is moving when the folder is read again', async () => {
        vi.mocked(backend.MoveDuplicates).mockReturnValue(new Promise(() => {}) as never);
        vi.mocked(backend.GetRecentFolders).mockResolvedValue(['/photos']);
        const { user, dialog } = await find();
        await user.click(within(dialog).getByRole('button', { name: 'Move 2 similar shots' }));
        // The new list starts with a photo that is still being moved.
        vi.mocked(backend.ScanDirectory).mockResolvedValue(['b.jpg', 'd.jpg'].map(name => photo(name)));
        await user.click(screen.getByTitle('/photos'));
        await waitFor(() => expect(shown()).toEqual(['d.jpg']));

        expect(highlighted()).toBe('d.jpg');
        press('p');
        await waitFor(() => expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/photos/d.jpg'], '/photos', 'pick'));
        expect(backend.SetPhotoFlags).toHaveBeenCalledOnce();
    });

    it('says which files could not be moved', async () => {
        vi.mocked(backend.MoveDuplicates).mockResolvedValue(MoveDuplicatesResult.createFrom(
            { moved: moved('b.jpg'), errors: ['c.jpg: permission denied'], cancelled: false }));
        const { user, dialog } = await find();
        await user.click(within(dialog).getByRole('button', { name: 'Move 2 similar shots' }));

        expect(await screen.findByText(/Moved 1 of 2 files\. 1 could not be moved: c\.jpg: permission denied/)).toBeTruthy();
        expect(shown()).toEqual(['a.jpg', 'c.jpg', 'd.jpg', 'e.jpg', 'f.jpg']);
    });

    it('moves nothing when the dialog is cancelled', async () => {
        const { user, dialog } = await find();
        await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));

        expect(screen.queryByRole('dialog')).toBeNull();
        expect(backend.MoveDuplicates).not.toHaveBeenCalled();
        press('Escape');
        expect(shown()).toEqual(['a.jpg', 'd.jpg', 'e.jpg', 'f.jpg']);
    });

    it('leaves the window usable while it searches, and says nothing when stopped', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        let fail: (reason: Error) => void = () => {};
        vi.mocked(backend.FindDuplicates).mockReturnValue(new Promise((_, reject) => { fail = reject; }) as never);
        const user = await openFolder();
        await user.click(screen.getByRole('button', { name: /similar shots/i }));

        expect(screen.queryByRole('dialog')).toBeNull();
        press('ArrowRight');
        press('p');
        press('4');
        expect(highlighted()).toBe('b.jpg');
        await waitFor(() => expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/photos/b.jpg'], '/photos', 'pick'));
        expect(backend.SetPhotoRatings).toHaveBeenCalledWith(['/photos/b.jpg'], 4);

        await act(async () => fail(new Error('context canceled')));
        // Buttons have an empty status of their own, for when they are busy.
        expect(screen.queryAllByRole('status').filter(status => status.textContent)).toEqual([]);
    });

    it('says so when nothing is found', async () => {
        vi.mocked(backend.FindDuplicates).mockResolvedValue(DedupeResult.createFrom(
            { uniquePhotos: [], duplicateGroups: [], notCompared: 1 }));
        const user = await openFolder();
        await user.click(screen.getByRole('button', { name: /similar shots/i }));

        expect(await screen.findByText('No duplicates found. No files were moved. 1 photo could not be compared.')).toBeTruthy();
    });
});

describe('analysis', () => {
    it('shows why it can\'t start and can be started again', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ enabled: true, plugins: [] } as never);
        vi.mocked(backend.RunAIAnalysis).mockRejectedValue(new Error('models are missing'));
        const user = await openFolder();
        await user.click(screen.getByRole('button', { name: 'Analyze with AI' }));

        expect(await screen.findByText(/models are missing/)).toBeTruthy();
        await user.click(screen.getByRole('button', { name: 'Analyze with AI' }));
        expect(backend.RunAIAnalysis).toHaveBeenCalledTimes(2);
    });

    // As after a restart: no job is listed, only the saved results say how far it got.
    const cases = [
        { name: 'says what is left of a partly analyzed folder', scored: 1, left: `${names.length - 1} photos not analyzed` },
        { name: 'offers a first analysis of a folder without results', scored: 0, left: null },
        { name: 'has nothing to continue once every photo has a score', scored: names.length, left: null },
    ];
    for (const { name, scored, left } of cases) {
        it(name, async () => {
            vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ enabled: true, plugins: [] } as never);
            vi.mocked(backend.GetAIResults).mockResolvedValue({
                scores: names.slice(0, scored).map(n => ({ photoPath: `/photos/${n}`, overallScore: 1, faceCount: 0 })),
                clusters: [], hiddenClusters: [],
            } as never);
            const user = await openFolder();

            expect(screen.queryByText(/not analyzed/)?.textContent ?? null).toBe(left);
            await user.click(screen.getByRole('button', { name: left ? 'Continue analysis' : 'Analyze with AI' }));
            expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/photos');
            expect(screen.queryByText(/not analyzed/)).toBeNull();
        });
    }

    it('offers to continue a run that was paused while it described photos', async () => {
        vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ enabled: true, plugins: [] } as never);
        vi.mocked(backend.GetAIResults).mockResolvedValue({
            scores: names.map(n => ({ photoPath: `/photos/${n}`, overallScore: 1, faceCount: 0 })),
            clusters: [], hiddenClusters: [], undescribed: [`/photos/${names[0]}`, '/photos/gone.jpg'],
        } as never);
        const user = await openFolder();

        // A photo that is no longer there is not counted.
        expect(screen.getByText('1 photo not described')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: 'Continue analysis' }));
        expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/photos');
    });
});

describe('menu', () => {
    it('opens Settings and toggles the inspector', async () => {
        render(<App />);
        const hidden = () => document.querySelector<HTMLElement>('aside[aria-label="Inspector"]')!.hidden;

        send('menu:ai-panel');
        expect(hidden()).toBe(false);
        send('menu:ai-panel');
        expect(hidden()).toBe(true);
        send('menu:settings');
        expect(await screen.findByRole('region', { name: 'Settings' })).toBeTruthy();
        send('menu:grid');
        expect(screen.queryByRole('region', { name: 'Settings' })).toBeNull();
    });
});

describe('a folder load', () => {
    it('adds the batches that arrive after the first one', async () => {
        const user = userEvent.setup();
        let finish: (photos: Photo[]) => void = () => {};
        vi.mocked(backend.ScanDirectory).mockReturnValue(new Promise(resolve => { finish = resolve; }) as never);
        render(<App />);
        await user.click(screen.getByRole('button', { name: /open folder/i }));
        const scanId = vi.mocked(backend.ScanDirectory).mock.calls[0][1];
        await act(async () => finish([photo('a.jpg')]));

        send('scan-batch', { scanId, photos: [{ Path: '/photos/b.jpg' }] });

        await waitFor(() => expect(shown()).toEqual(['a.jpg', 'b.jpg']));
    });

    it('takes video lengths that arrive late, until they are complete', async () => {
        vi.mocked(backend.ScanDirectory).mockResolvedValue([photo('a.mov', { IsVideo: true, Duration: 0 })]);
        await openFolder();
        send('video-duration-ready', { path: '/photos/a.mov', duration: 65 });
        expect(grid().textContent).toContain('1:05');
        send('video-duration-complete');
        send('video-duration-ready', { path: '/photos/a.mov', duration: 5 });
        expect(grid().textContent).toContain('1:05');
    });

    it('opens a folder whose saved ratings can\'t be read', async () => {
        vi.mocked(backend.GetRatingsForDirectory).mockRejectedValue(new Error('database is busy'));
        await openFolder();

        expect(shown()).toEqual(names);
        expect(screen.queryByText('Loading...')).toBeNull();
    });
});

describe('undo', () => {
    const counts = () => vi.mocked(backend.UndoDuplicateMove).mock.calls.length
        + vi.mocked(backend.UndoRejectMove).mock.calls.length;

    it('takes a pick back with Command+Z and does it again with Shift', async () => {
        vi.mocked(backend.SetMarks).mockResolvedValue([]);
        await openFolder();
        press('ArrowRight');
        press('p');
        press('ArrowRight');

        await act(async () => { press('z', { metaKey: true }); });
        expect(backend.SetMarks).toHaveBeenLastCalledWith('/photos', [expect.objectContaining(
            { path: '/photos/b.jpg', setFlag: true, flagFrom: 'pick', flagTo: 'none', setStars: false })]);
        // The view goes back to the photo of the step.
        expect(highlighted()).toBe('b.jpg');
        expect(await screen.findByText('Undid: Pick b.jpg')).toBeTruthy();

        await act(async () => { press('Z', { metaKey: true, shiftKey: true }); });
        expect(backend.SetMarks).toHaveBeenLastCalledWith('/photos', [expect.objectContaining(
            { flagFrom: 'none', flagTo: 'pick' })]);
    });

    it('puts a move of similar shots back with Command+Z, and only once', async () => {
        const shot = (name: string) => ({ files: [photo(name)], sidecars: [] });
        vi.mocked(backend.FindDuplicates).mockResolvedValue(DedupeResult.createFrom({
            uniquePhotos: [], notCompared: 0, duplicateGroups: [{ keep: shot('a.jpg'), duplicates: [shot('b.jpg')] }],
        }));
        vi.mocked(backend.MoveDuplicates).mockResolvedValue(MoveDuplicatesResult.createFrom({
            moved: [{ originalPath: '/photos/b.jpg', movedPath: '/photos/duplicates/b.jpg' }], errors: [], cancelled: false,
        }));
        vi.mocked(backend.UndoDuplicateMove).mockResolvedValue(UndoDuplicatesResult.createFrom(
            { restored: 1, renamed: [], missing: [], errors: [], cancelled: false }));
        const user = await openFolder();
        storedOnce('b.jpg');
        await user.click(sources().getByRole('button', { name: /Similar shots/ }));
        await confirmMove(user);
        await screen.findByText('Moved 1 of 1 files.');

        await act(async () => { press('z', { metaKey: true }); });
        expect(await screen.findByText('Restored 1 file.')).toBeTruthy();
        await act(async () => { press('z', { metaKey: true }); });
        expect(counts()).toBe(1);
    });

    const shot = (name: string) => ({ files: [photo(name)], sidecars: [] });
    const similar = (name: string) => {
        vi.mocked(backend.FindDuplicates).mockResolvedValue(DedupeResult.createFrom({
            uniquePhotos: [], notCompared: 0, duplicateGroups: [{ keep: shot('a.jpg'), duplicates: [shot(name)] }],
        }));
        return MoveDuplicatesResult.createFrom({
            moved: [{ originalPath: `/photos/${name}`, movedPath: `/photos/duplicates/${name}` }], errors: [], cancelled: false,
        });
    };
    // What the search stored, read once and gone afterwards, as after a move.
    // Listed until its photo has been moved; it is read more than once before that.
    const storedOnce = (name: string) => {
        const moves = vi.mocked(backend.MoveDuplicates).mock.calls.length;
        const group = SimilarGroup.createFrom({
            shots: ['a.jpg', name].map((file, i) => ({ keep: i === 0, files: [photo(file)], sidecars: [] })),
        });
        vi.mocked(backend.GetSimilarGroups).mockImplementation(async () =>
            vi.mocked(backend.MoveDuplicates).mock.calls.length > moves ? [] : [group]);
    };
    async function confirmMove(user: ReturnType<typeof userEvent.setup>) {
        await user.click(await screen.findByRole('button', { name: /^Move 1 similar shot…/ }));
        await user.click(await screen.findByRole('button', { name: 'Move 1 similar shot' }));
    }
    const sources = () => within(screen.getByRole('navigation', { name: 'Sources' }));
    async function moveSimilar(user: ReturnType<typeof userEvent.setup>) {
        storedOnce('b.jpg');
        await user.click(sources().getByRole('button', { name: /Similar shots/ }));
        await confirmMove(user);
    }

    it('reads the groups of similar shots again after rejects were moved', async () => {
        vi.mocked(backend.PlanRejects).mockResolvedValue(RejectPlan.createFrom(
            { id: 'one', shots: [{ photo: '/photos/a.jpg', files: ['/photos/a.jpg'] }], files: 1, bytes: 5, partnersStay: 0, notFound: [] }));
        vi.mocked(backend.MoveRejects).mockResolvedValue(MoveRejectsResult.createFrom(
            { moved: [{ originalPath: '/photos/a.jpg', movedPath: '/photos/r/a.jpg' }], skipped: [], errors: [], cancelled: false }));
        const user = await openFolder();
        press('x');
        await user.click(sources().getByRole('button', { name: /^Rejected/ }));
        vi.mocked(backend.GetSimilarGroups).mockClear();
        await user.click(screen.getByRole('button', { name: /^Move 1 reject…/ }));
        await user.click(await screen.findByRole('button', { name: 'Move rejects' }));

        await waitFor(() => expect(backend.GetSimilarGroups).toHaveBeenCalledWith('/photos'));
    });

    it('withdraws the Undo of the rejects notice once Command+Z has put them back', async () => {
        vi.mocked(backend.PlanRejects).mockResolvedValue(RejectPlan.createFrom(
            { id: 'one', shots: [{ photo: '/photos/a.jpg', files: ['/photos/a.jpg'] }], files: 1, bytes: 5, partnersStay: 0, notFound: [] }));
        vi.mocked(backend.MoveRejects).mockResolvedValue(MoveRejectsResult.createFrom(
            { moved: [{ originalPath: '/photos/a.jpg', movedPath: '/photos/r/a.jpg' }], skipped: [], errors: [], cancelled: false }));
        vi.mocked(backend.UndoRejectMove).mockResolvedValue(UndoDuplicatesResult.createFrom(
            { restored: 1, renamed: [], missing: [], errors: [], cancelled: false }));
        const user = await openFolder();
        press('x');
        await user.click(sources().getByRole('button', { name: /^Rejected/ }));
        await user.click(screen.getByRole('button', { name: /^Move 1 reject…/ }));
        await user.click(await screen.findByRole('button', { name: 'Move rejects' }));
        expect(await screen.findByRole('button', { name: 'Undo' })).toBeTruthy();

        await act(async () => { press('z', { metaKey: true }); });
        await waitFor(() => expect(screen.queryByRole('button', { name: 'Undo' })).toBeNull());
        expect(counts()).toBe(1);
    });

    it('offers no Undo for a move of similar shots that ended in a folder no longer open', async () => {
        const result = similar('b.jpg');
        let finish: () => void = () => {};
        vi.mocked(backend.MoveDuplicates).mockReturnValue(new Promise(resolve => {
            finish = () => resolve(result);
        }) as never);
        const user = await openFolder();
        await moveSimilar(user);
        vi.mocked(backend.SelectDirectory).mockResolvedValue('/other');
        vi.mocked(backend.ScanDirectory).mockResolvedValue([Photo.createFrom(
            { Path: '/other/z.jpg', ThumbnailPath: '', TrimStart: 0, TrimEnd: 0 })]);
        press('o', { metaKey: true });
        await send('menu:open-folder');
        await waitFor(() => expect(shown()).toEqual(['z.jpg']));

        await act(async () => finish());
        expect(await screen.findByText('Moved 1 of 1 files.')).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Undo' })).toBeNull();
    });

    it('goes to the photo of the step when a filter had hidden it', async () => {
        vi.mocked(backend.SetMarks).mockResolvedValue([]);
        const user = await openFolder();
        await user.click(sources().getByRole('button', { name: /^Unreviewed/ }));
        (document.activeElement as HTMLElement).blur();
        press('ArrowRight');
        press('P', { shiftKey: true });
        press('ArrowRight');
        expect(shown()).not.toContain('b.jpg');
        expect(highlighted()).toBe('d.jpg');

        await act(async () => { press('z', { metaKey: true }); });
        expect(highlighted()).toBe('b.jpg');
    });
});

describe('command box', () => {
    it('opens with Command+K and runs a command on the current photo', async () => {
        vi.mocked(backend.GetRecentShoots).mockResolvedValue([]);
        const user = await openFolder();
        press('ArrowRight');
        press('k', { metaKey: true });
        await screen.findByRole('dialog', { name: 'Commands' });
        await user.keyboard('reject{Enter}');

        await waitFor(() => expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/photos/b.jpg'], '/photos', 'reject'));
        expect(screen.queryByRole('dialog', { name: 'Commands' })).toBeNull();
    });

    it('shows the same setting again, also after another search there', async () => {
        vi.mocked(backend.GetRecentShoots).mockResolvedValue([]);
        const user = await openFolder();
        const takeTheme = async () => {
            // From the search box of the settings the second time.
            fireEvent.keyDown(document.activeElement ?? window, { key: 'k', ctrlKey: true });
            await screen.findByRole('dialog', { name: 'Commands' });
            await user.keyboard('theme{Enter}');
        };
        const search = () => screen.findByRole<HTMLInputElement>('searchbox', { name: 'Search settings' });
        await takeTheme();
        await waitFor(async () => expect((await search()).value).toBe('Theme'));
        await user.clear(await search());
        await user.type(await search(), 'cloud');
        await takeTheme();

        await waitFor(async () => expect((await search()).value).toBe('Theme'));
    });
});

describe('a request of a connected program', () => {
    it('opens the usual dialog, which says who asked', async () => {
        vi.mocked(backend.GetAgentRequests).mockResolvedValue([{
            turn: 0, id: 'r1', state: 'open', kind: 'rejects', folder: '/photos', from: 'Nightly script',
            title: 'Nightly script asks to move 1 rejected photo aside.',
        }] as never);
        vi.mocked(backend.PlanRejects).mockResolvedValue(RejectPlan.createFrom(
            { id: 'one', shots: [{ photo: '/photos/a.jpg', files: ['/photos/a.jpg'] }], files: 1, bytes: 5, partnersStay: 0, notFound: [] }));
        const user = await openFolder();

        await user.click(screen.getByRole('button', { name: '1 waiting for you' }));
        await user.click(await screen.findByRole('button', { name: 'Review…' }));

        const dialog = await screen.findByRole('alertdialog');
        expect(within(dialog).getByText('Nightly script asked for this.')).toBeTruthy();
        expect(backend.MoveRejects).not.toHaveBeenCalled();
    });
});
