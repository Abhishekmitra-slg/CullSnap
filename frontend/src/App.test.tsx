import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../wailsjs/go/app/App';
import { app, model } from '../wailsjs/go/models';
import * as runtime from '../wailsjs/runtime/runtime';
import App from './App';

vi.mock('../wailsjs/go/app/App');
vi.mock('../wailsjs/runtime/runtime');

const photo = model.Photo.createFrom({ Path: '/photos/a.jpg', ThumbnailPath: '', TrimStart: 0, TrimEnd: 0 });

beforeEach(() => {
    // jsdom has no layout, so it lacks ResizeObserver.
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        unobserve() {}
        disconnect() {}
    });
    // Every backend call answers with nothing unless a test needs a value.
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockResolvedValue(undefined);
    vi.mocked(backend.SelectDirectory).mockResolvedValue('/photos');
    vi.mocked(backend.GetExportPlace).mockResolvedValue(
        app.ExportPlace.createFrom({ destination: '/exports', folderExists: false, freeBytes: -1 }));
    vi.mocked(backend.ScanDirectory).mockResolvedValue([photo]);
    vi.mocked(runtime.EventsOn).mockReturnValue(() => {});
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});

// openFolder renders the app with one photo, which is then the active one.
async function openFolder() {
    const user = userEvent.setup();
    render(<App />);
    await user.click(screen.getByRole('button', { name: /open folder/i }));
    await waitFor(() => expect(backend.PreloadThumbnailsForPhotos).toHaveBeenCalled());
    return user;
}

const press = (key: string, init: KeyboardEventInit = {}) => fireEvent.keyDown(window, { key, ...init });

describe('photo shortcuts', () => {
    it('select and rate the active photo', async () => {
        await openFolder();
        press('s');
        press('3');
        await waitFor(() => expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/photos/a.jpg'], '/photos', 'pick'));
        expect(backend.SetPhotoRatings).toHaveBeenCalledWith(['/photos/a.jpg'], 3);
    });

    it('do nothing while the export folder name is typed', async () => {
        const user = await openFolder();
        press('s');
        await user.click(screen.getByRole('button', { name: 'Export (1)' }));
        const name = await screen.findByRole('textbox');
        await user.clear(name);
        await user.type(name, 'as 123');

        expect((name as HTMLInputElement).value).toBe('as 123');
        expect(backend.SetPhotoFlags).toHaveBeenCalledOnce();
        expect(backend.SetPhotoRatings).not.toHaveBeenCalled();
    });

    it('do nothing while the settings cover the photos, until Escape closes them', async () => {
        const user = await openFolder();
        await user.click(screen.getByRole('button', { name: 'Settings' }));
        await screen.findByRole('region', { name: 'Settings' });
        press('s');
        press('5');

        expect(backend.SetPhotoFlags).not.toHaveBeenCalled();
        expect(backend.SetPhotoRatings).not.toHaveBeenCalled();

        await user.keyboard('{Escape}');
        expect(screen.queryByRole('region', { name: 'Settings' })).toBeNull();
        press('5');
        await waitFor(() => expect(backend.SetPhotoRatings).toHaveBeenCalledWith(['/photos/a.jpg'], 5));
    });

    it('ignore combinations that belong to the system', async () => {
        await openFolder();
        press('s', { metaKey: true });
        press('1', { ctrlKey: true });

        expect(backend.SetPhotoFlags).not.toHaveBeenCalled();
        expect(backend.SetPhotoRatings).not.toHaveBeenCalled();
    });
});

describe('selection', () => {
    const exportButton = (count: number) => screen.getByRole('button', { name: `Export (${count})` });

    it('is restored when a folder is opened again', async () => {
        vi.mocked(backend.GetSelections).mockResolvedValue({ '/photos/a.jpg': true });
        await openFolder();
        expect(exportButton(1)).toBeTruthy();
    });

    it('can be taken back', async () => {
        await openFolder();
        press('s');
        await waitFor(() => expect(exportButton(1)).toBeTruthy());
        press('s');
        await waitFor(() => expect(exportButton(0)).toBeTruthy());
        expect(backend.SetPhotoFlags).toHaveBeenLastCalledWith(['/photos/a.jpg'], '/photos', 'none');
    });

    it('is undone when it cannot be saved', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        vi.mocked(backend.SetPhotoFlags).mockRejectedValue(new Error('disk full'));
        await openFolder();
        press('s');
        await waitFor(() => expect(backend.SetPhotoFlags).toHaveBeenCalled());
        await waitFor(() => expect(exportButton(0)).toBeTruthy());
    });
});

describe('several photos', () => {
    const second = model.Photo.createFrom({ Path: '/photos/b.jpg', ThumbnailPath: '', TrimStart: 0, TrimEnd: 0 });

    beforeEach(() => vi.mocked(backend.ScanDirectory).mockResolvedValue([photo, second]));

    it('are all marked with one call, and said how many', async () => {
        await openFolder();
        press('a', { metaKey: true });
        expect(screen.getByRole('toolbar', { name: 'Selected photos' }).textContent).toContain('2 selected');
        press('p');
        press('4');

        await waitFor(() => expect(backend.SetPhotoRatings).toHaveBeenCalledExactlyOnceWith(['/photos/a.jpg', '/photos/b.jpg'], 4));
        expect(backend.SetPhotoFlags).toHaveBeenCalledExactlyOnceWith(['/photos/a.jpg', '/photos/b.jpg'], '/photos', 'pick');
    });

    it.each([['Escape', {}], ['d', { ctrlKey: true }], ['ArrowRight', {}]])('go back to one with %s', async (key, init) => {
        await openFolder();
        press('a', { ctrlKey: true });
        press(key, init);

        expect(screen.queryByRole('toolbar', { name: 'Selected photos' })).toBeNull();
    });

    it('can be a range made with Shift and the arrows', async () => {
        await openFolder();
        press('ArrowRight', { shiftKey: true });
        press('s');

        await waitFor(() => expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/photos/a.jpg', '/photos/b.jpg'], '/photos', 'pick'));
    });
});

describe('export results', () => {
    // exportSelected selects the active photo and exports it under the suggested name.
    const confirmButton = () => screen.getByRole('button', { name: 'Export' }) as HTMLButtonElement;
    async function exportSelected() {
        const user = await openFolder();
        press('s');
        await user.click(screen.getByRole('button', { name: 'Export (1)' }));
        await waitFor(() => expect(confirmButton().disabled).toBe(false));
        await user.click(confirmButton());
    }

    it('keeps the pick of what was exported and says how many', async () => {
        vi.mocked(backend.ExportPhotos).mockResolvedValue(
            model.ExportResult.createFrom({ exported: ['/photos/a.jpg'], failures: [] }));
        await exportSelected();

        expect(await screen.findByText('Exported 1 item')).toBeTruthy();
        expect(screen.getByRole('button', { name: 'Export (1)' })).toBeTruthy();
    });

    it('lists failed files and keeps them selected', async () => {
        vi.mocked(backend.ExportPhotos).mockResolvedValue(
            model.ExportResult.createFrom({ exported: [], failures: [{ path: '/photos/a.jpg', reason: 'disk full' }] }));
        await exportSelected();

        expect((await screen.findByRole('alertdialog')).textContent).toContain('disk full');
        // Behind the dialog, so hidden from the accessibility tree.
        expect(screen.getByRole('button', { name: 'Export (1)', hidden: true })).toBeTruthy();
    });
});


describe('first start', () => {
    // send delivers an event of the backend to everyone who listens for it.
    const send = (event: string, data?: unknown) => act(() => {
        for (const [name, handler] of vi.mocked(runtime.EventsOn).mock.calls) {
            if (name === event) handler(data);
        }
    });
    const clip = model.Photo.createFrom({ Path: '/photos/b.mov', ThumbnailPath: '', IsVideo: true, Duration: 0 });
    const ready = model.Photo.createFrom({ ...photo, ThumbnailPath: '/thumbs/a.jpg' });

    beforeEach(() => {
        vi.mocked(backend.ScanDirectory).mockResolvedValue([photo, clip]);
        vi.mocked(backend.PreloadThumbnailsForPhotos).mockResolvedValue([ready, clip]);
    });

    it('loads the missing thumbnails once FFmpeg is there', async () => {
        await openFolder();
        await act(async () => {});
        vi.mocked(backend.PreloadThumbnailsForPhotos).mockClear();
        send('ffmpeg-ready');

        await waitFor(() => expect(backend.PreloadThumbnailsForPhotos).toHaveBeenCalledOnce());
        const asked = vi.mocked(backend.PreloadThumbnailsForPhotos).mock.calls[0][0];
        expect(asked.map(p => p.Path)).toEqual(['/photos/b.mov']);
    });

    it('says why videos have no picture when FFmpeg cannot be installed', async () => {
        await openFolder();
        expect(screen.queryByText(/video tools/)).toBeNull();
        send('ffmpeg-failed');
        expect(await screen.findByText(/video tools/)).toBeTruthy();
    });
});

describe('analyzing from scratch', () => {
    // analyseAgain confirms the dialog for a folder in which Mia was found.
    async function analyseAgain() {
        vi.mocked(backend.GetAIResults).mockResolvedValue({
            scores: [{ photoPath: '/photos/a.jpg', overallScore: 0.8, faceCount: 1 }],
            clusters: [{ id: 1, label: 'Mia', photoCount: 1, representativePath: '/photos/a.jpg', photoPaths: ['/photos/a.jpg'] }],
        } as never);
        vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ enabled: true, ready: true } as never);
        const user = await openFolder();
        press('a');
        await user.click(screen.getByRole('button', { name: /^faces/i }));
        await screen.findByText('Mia');
        await user.click(await screen.findByRole('button', { name: /re-analyze from scratch/i }));
        await user.click(await screen.findByRole('button', { name: 'Analyze again' }));
    }

    it('keeps the results on the screen when the folder cannot be read', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        vi.mocked(backend.ClearAIData).mockRejectedValue(new Error('open folder: no such file'));
        await analyseAgain();

        expect((await screen.findAllByText(/no such file/)).length).toBeGreaterThan(0);
        expect(screen.getByText('Mia')).toBeTruthy();
        expect(backend.RunAIAnalysis).not.toHaveBeenCalled();
    });

    it('starts without the earlier results', async () => {
        await analyseAgain();

        await waitFor(() => expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/photos'));
        expect(screen.queryByText('Mia')).toBeNull();
    });
});

describe('move of earlier imports', () => {
    // emit calls the handlers that the app has registered for an event.
    const emit = (event: string, data?: unknown) => act(async () => {
        const handlers = vi.mocked(runtime.EventsOn).mock.calls.filter(([name]) => name === event);
        handlers.forEach(([, handler]) => handler(data));
    });

    it.each([
        ['/photos', '/Pictures/CullSnap Imports/photos'],
        ['/pho', undefined],
    ])('reloads the open folder only if it moved (%s)', async (from, reloaded) => {
        await openFolder();
        vi.mocked(backend.ScanDirectory).mockClear();
        vi.mocked(backend.GetRecentFolders).mockClear();
        await emit('imports-moved', { moved: [{ from, to: '/Pictures/CullSnap Imports/photos' }] });

        expect(backend.GetRecentFolders).toHaveBeenCalled();
        if (reloaded) await waitFor(() => expect(backend.ScanDirectory).toHaveBeenCalledWith(reloaded, expect.any(String)));
        else expect(backend.ScanDirectory).not.toHaveBeenCalled();
    });

    it('asks first and keeps shortcuts off meanwhile', async () => {
        await openFolder();
        vi.mocked(backend.GetImportsMove).mockResolvedValue(app.ImportsMoveStatus.createFrom({
            moved: [], pendingPhotos: 2, pendingBytes: 10, targetDir: '/Pictures', problems: [], running: false,
        }));
        await emit('app-ready');
        await screen.findByRole('dialog', { name: 'Imported photos' });
        press('3');
        expect(backend.SetPhotoRatings).not.toHaveBeenCalled();
    });
});
