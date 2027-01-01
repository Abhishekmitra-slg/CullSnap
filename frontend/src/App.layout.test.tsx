/** The window layout: views, panes and the entries of the sidebar. */
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../wailsjs/go/app/App';
import { app, model } from '../wailsjs/go/models';
import App from './App';
import { emit, reset } from './hooks/fakeRuntime';
import { resetJobs } from './jobsStore';
import { mediaURL } from './mediaURL';

vi.mock('../wailsjs/go/app/App');
vi.mock('../wailsjs/runtime/runtime', () => import('./hooks/fakeRuntime'));
// Every grid cell asks for an address each time it is drawn, which counts the draws.
vi.mock('./mediaURL', () => ({ mediaURL: vi.fn((path: string) => path) }));

const photo = (name: string) =>
    model.Photo.createFrom({ Path: `/photos/${name}`, ThumbnailPath: '', TrimStart: 0, TrimEnd: 0 });
const names = ['a.jpg', 'b.jpg', 'c.jpg'];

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
    // jsdom has no real pointer to capture.
    Element.prototype.setPointerCapture = () => {};
    vi.stubGlobal('innerWidth', 1440);
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockResolvedValue(undefined);
    vi.mocked(backend.SelectDirectory).mockResolvedValue('/photos');
    vi.mocked(backend.ScanDirectory).mockResolvedValue(names.map(photo));
});

afterEach(() => {
    cleanup();
    reset();
    resetJobs();
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
});

const press = (key: string, init: KeyboardEventInit = {}) => fireEvent.keyDown(window, { key, ...init });
const cards = () => Array.from(document.querySelectorAll<HTMLElement>('.grid-panel > div:first-child .thumbnail-card'));
const shown = () => cards().map(card => card.querySelector('img')!.alt);
const highlighted = () => cards().find(card => card.classList.contains('active'))?.querySelector('img')!.alt;
const viewer = () => document.querySelector('.viewer-panel');
const inspector = () => document.querySelector<HTMLElement>('aside')!;
const separator = (name: string) => screen.getByRole('separator', { name });
const savedLayout = () => JSON.parse(vi.mocked(backend.SaveLayout).mock.lastCall![0]);

async function openFolder() {
    const user = userEvent.setup();
    render(<App />);
    await user.click(screen.getByRole('button', { name: 'Open Folder' }));
    await waitFor(() => expect(backend.PreloadThumbnailsForPhotos).toHaveBeenCalled());
    await act(async () => {});
    return user;
}

describe('with no folder open', () => {
    it('shows one empty pane, not a grid and a viewer', () => {
        render(<App />);

        expect(screen.getByRole('button', { name: 'Open Folder' })).toBeTruthy();
        expect(viewer()).toBeNull();
        expect(screen.queryByRole('separator', { name: 'Grid width' })).toBeNull();
    });
});

describe('the views', () => {
    it('switch with G and E, and Escape goes back only after Enter', async () => {
        await openFolder();
        expect(viewer()).toBeTruthy();

        press('g');
        expect(viewer()).toBeNull();
        expect(screen.queryByRole('separator', { name: 'Grid width' })).toBeNull();

        press('Enter');
        expect(viewer()).toBeTruthy();
        press('Escape');
        expect(viewer()).toBeNull();

        press('e');
        press('Escape');
        expect(viewer()).toBeTruthy();
    });

    it('open a photo with a double click in the grid', async () => {
        const user = await openFolder();
        press('g');

        await user.dblClick(cards()[2]);

        expect(viewer()).toBeTruthy();
        expect(highlighted()).toBe('c.jpg');
    });
});

describe('the panes', () => {
    it('start with the inspector closed, which I opens', async () => {
        await openFolder();
        expect(inspector().hidden).toBe(true);

        press('i');

        expect(inspector().hidden).toBe(false);
    });

    it('hide together with H and come back as they were', async () => {
        await openFolder();
        press('h');
        expect(screen.queryByRole('separator', { name: 'Sidebar width' })).toBeNull();

        press('h');

        expect(separator('Sidebar width')).toBeTruthy();
        expect(inspector().hidden).toBe(true);
    });

    it('are resized with the arrow keys, which leave the photo alone', async () => {
        await openFolder();
        const grid = separator('Grid width');
        expect(grid.getAttribute('aria-valuenow')).toBe('432');

        fireEvent.keyDown(grid, { key: 'ArrowRight' });

        expect(grid.getAttribute('aria-valuenow')).toBe('448');
        expect(highlighted()).toBe('a.jpg');
        fireEvent.doubleClick(grid);
        expect(grid.getAttribute('aria-valuenow')).toBe('432');
    });

    it('draw no grid cell while a divider is dragged', async () => {
        vi.useFakeTimers({ toFake: ['requestAnimationFrame', 'cancelAnimationFrame'] });
        await openFolder();
        const grid = separator('Grid width');
        const shell = grid.parentElement!;
        const draws = vi.mocked(mediaURL).mock.calls.length;

        fireEvent.pointerDown(grid, { button: 0, clientX: 600 });
        fireEvent.pointerMove(grid, { clientX: 650 });
        act(() => { vi.advanceTimersToNextFrame(); });

        expect(shell.style.getPropertyValue('--grid-width')).toBe('482px');
        expect(vi.mocked(mediaURL).mock.calls.length).toBe(draws);

        fireEvent.pointerUp(grid, { clientX: 650 });

        expect(grid.getAttribute('aria-valuenow')).toBe('482');
        expect(shell.hasAttribute('data-resizing')).toBe(false);
    });

    it('are saved after a change, and not before one', async () => {
        await openFolder();
        await act(() => new Promise(resolve => setTimeout(resolve, 600)));
        expect(backend.SaveLayout).not.toHaveBeenCalled();

        press('g');
        act(() => emit('menu:sidebar'));

        await waitFor(() => expect(backend.SaveLayout).toHaveBeenCalledTimes(1));
        expect(savedLayout()).toMatchObject({ view: 'grid', hidden: { sidebar: true, inspector: true } });
    });

    it('come back as they were saved', async () => {
        vi.mocked(backend.GetLayout).mockResolvedValue('{"sidebar":300,"view":"grid"}');

        render(<App />);

        await waitFor(() => expect(separator('Sidebar width').getAttribute('aria-valuenow')).toBe('300'));
        expect(viewer()).toBeNull();
    });
});

describe('the sidebar', () => {
    // The sidebar's entries, whose names the filter chips share.
    const entry = (name: RegExp) => within(document.querySelector<HTMLElement>('nav, aside')!).getByRole('button', { name });

    it('counts and shows the picked and the unreviewed photos', async () => {
        const user = await openFolder();
        press('p');
        await waitFor(() => expect(entry(/^Picked/).textContent).toBe('Picked1'));
        expect(entry(/^Unreviewed/).textContent).toBe('Unreviewed2');

        await user.click(entry(/^Picked/));

        expect(shown()).toEqual(['a.jpg']);
    });

    it('keeps the photo that was just reviewed until the person moves on', async () => {
        const user = await openFolder();
        await user.click(entry(/^Unreviewed/));

        press('3');
        await waitFor(() => expect(entry(/^Unreviewed/).textContent).toBe('Unreviewed2'));
        expect(shown()).toEqual(['a.jpg', 'b.jpg', 'c.jpg']);
        press('ArrowRight');

        expect(shown()).toEqual(['b.jpg', 'c.jpg']);
        expect(highlighted()).toBe('b.jpg');
    });

    it('makes a photo of the entry current', async () => {
        const user = await openFolder();
        press('p');
        press('ArrowRight');

        await user.click(entry(/^Unreviewed/));

        expect(highlighted()).toBe('b.jpg');
    });

    it('says so when a recent folder is gone, and takes it off the list', async () => {
        vi.mocked(backend.GetRecentFolders).mockResolvedValue(['/old/wedding']);
        vi.mocked(backend.FolderExists).mockResolvedValue(false);
        const user = userEvent.setup();
        render(<App />);

        await user.click(await screen.findByRole('button', { name: 'wedding' }));

        expect((await screen.findByRole('alert')).textContent).toContain('can’t be found');
        expect(backend.ScanDirectory).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', { name: 'Remove from list' }));
        expect(backend.RemoveRecentFolder).toHaveBeenCalledWith('/old/wedding');
    });
});

describe('background work', () => {
    const job = (extra: Record<string, unknown>) => ({
        id: 1, kind: 'analysis', dir: '/photos', done: 0, total: 3, unit: 'photos', step: 'scoring', state: 'running',
        message: '', canStop: true, started: Date.now() - 2000, ended: 0, ...extra,
    });

    it('is shown without drawing the grid again, and opens Activity from the status line', async () => {
        const user = await openFolder();
        // The run's start is news to the window, which may draw once for it.
        act(() => emit('jobs-changed', [job({ done: 1 })]));
        const draws = vi.mocked(mediaURL).mock.calls.length;

        act(() => emit('jobs-changed', [job({ done: 2 })]));

        expect(vi.mocked(mediaURL).mock.calls.length).toBe(draws);
        await user.click(screen.getByRole('button', { name: 'AI analysis 2 of 3' }));
        expect(inspector().hidden).toBe(false);
        expect(screen.getByRole('button', { name: 'Stop AI analysis' })).toBeTruthy();
    });

    it('can show again from Activity what an export could not copy', async () => {
        vi.mocked(backend.GetExportPlace).mockResolvedValue(
            app.ExportPlace.createFrom({ destination: '/out', folderExists: false, freeBytes: -1 }));
        vi.mocked(backend.ExportPhotos).mockResolvedValue(
            model.ExportResult.createFrom({ exported: [], failures: [{ path: '/photos/a.jpg', reason: 'disk full' }] }));
        const user = await openFolder();
        press('s');
        await user.click(screen.getByRole('button', { name: 'Export (1)' }));
        const confirm = await screen.findByRole('button', { name: 'Export' }) as HTMLButtonElement;
        await waitFor(() => expect(confirm.disabled).toBe(false));
        await user.click(confirm);
        await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: /close|ok/i }));
        act(() => emit('jobs-changed', [job({ kind: 'export', state: 'failed', message: 'No photo was exported', ended: Date.now() })]));
        press('i');
        await user.click(screen.getByRole('tab', { name: 'Activity' }));

        await user.click(screen.getByRole('button', { name: 'Show what failed' }));

        expect(screen.getByRole('alertdialog').textContent).toContain('disk full');
    });

    it('says in Activity what a finished analysis found, also after a cancel', async () => {
        const user = await openFolder();
        act(() => emit('ai:complete', { scored: 2, faces: 1, clusters: 1, cancelled: true, undescribed: 7, undescribable: 1 }));
        act(() => emit('jobs-changed', [job({ state: 'cancelled', ended: Date.now() })]));
        press('i');

        await user.click(screen.getByRole('tab', { name: 'Activity' }));

        expect(screen.getByText('Stopped')).toBeTruthy();
        expect(screen.getByText('2 photos analyzed, 1 face found.')).toBeTruthy();
        expect(screen.getByText('1 person in this folder.')).toBeTruthy();
        expect(screen.getByText(/^7 without a description yet/)).toBeTruthy();
        expect(screen.getByText(/^1 without a description because the AI failed/)).toBeTruthy();
    });
});

describe('the application menu', () => {
    it('opens a folder, changes the view and hides panes', async () => {
        render(<App />);
        act(() => emit('menu:open-folder'));
        await waitFor(() => expect(shown()).toHaveLength(names.length));

        act(() => emit('menu:grid'));
        expect(viewer()).toBeNull();
        act(() => emit('menu:cull'));
        expect(viewer()).not.toBeNull();
    });

    it('leaves what is behind a dialog alone', async () => {
        const user = await openFolder();
        await user.click(screen.getByRole('button', { name: 'Guide' }));
        await screen.findByRole('dialog', { name: 'CullSnap guide' });

        act(() => emit('menu:grid'));
        act(() => emit('menu:open-folder'));

        expect(viewer()).not.toBeNull();
        expect(backend.SelectDirectory).toHaveBeenCalledOnce();
    });
});
