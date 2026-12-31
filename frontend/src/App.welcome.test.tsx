import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../wailsjs/go/app/App';
import { app, model } from '../wailsjs/go/models';
import App from './App';
import { drop, reset } from './hooks/fakeRuntime';

vi.mock('../wailsjs/go/app/App');
vi.mock('../wailsjs/runtime/runtime', () => import('./hooks/fakeRuntime'));

const photo = model.Photo.createFrom({ Path: '/photos/a.jpg', ThumbnailPath: '', TrimStart: 0, TrimEnd: 0 });

beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        unobserve() {}
        disconnect() {}
    });
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockResolvedValue(undefined);
    vi.mocked(backend.ScanDirectory).mockResolvedValue([photo]);
    vi.mocked(backend.DroppedFolder).mockResolvedValue('/photos');
    vi.mocked(backend.ShouldShowKeysHint).mockResolvedValue(true);
});

afterEach(() => {
    cleanup();
    reset();
    vi.unstubAllGlobals();
    vi.resetAllMocks();
});

const dropFiles = (paths: string[]) => act(async () => { drop(paths); });

describe('dropping on the window', () => {
    it('opens the folder of what was dropped', async () => {
        render(<App />);
        expect(screen.getByRole('heading', { name: 'Drop a folder of photos here' })).toBeTruthy();

        await dropFiles(['/photos/a.jpg']);

        expect(backend.DroppedFolder).toHaveBeenCalledWith(['/photos/a.jpg']);
        await waitFor(() => expect(backend.ScanDirectory).toHaveBeenCalledWith('/photos', expect.any(String)));
        expect(screen.queryByRole('heading', { name: 'Drop a folder of photos here' })).toBeNull();
    });

    it('opens nothing for what is no folder and no photo', async () => {
        vi.mocked(backend.DroppedFolder).mockResolvedValue('');
        render(<App />);

        await dropFiles(['/notes.txt']);

        expect(backend.ScanDirectory).not.toHaveBeenCalled();
    });

    it('is ignored while the settings are open', async () => {
        const user = userEvent.setup();
        render(<App />);
        await user.click(screen.getByRole('button', { name: 'Settings' }));
        await screen.findByRole('region', { name: 'Settings' });

        await dropFiles(['/photos']);

        expect(backend.DroppedFolder).not.toHaveBeenCalled();
    });
});

describe('a late answer', () => {
    it('about a dropped folder does not open over a newer choice', async () => {
        let answer: (dir: string) => void = () => {};
        vi.mocked(backend.DroppedFolder).mockImplementation(() => new Promise(resolve => { answer = resolve; }) as never);
        const user = userEvent.setup();
        render(<App />);
        await dropFiles(['/photos']);

        await user.click(screen.getByRole('button', { name: 'Open Folder' }));
        await act(async () => answer('/photos'));

        expect(backend.ScanDirectory).not.toHaveBeenCalledWith('/photos', expect.anything());
    });

    it('about a recent folder does not open behind the sheet that adds photos', async () => {
        vi.mocked(backend.GetRecentShoots).mockResolvedValue([
            app.RecentShoot.createFrom({ path: '/shoots/Harbour', photos: 2, date: '', cover: '' }),
        ]);
        let answer: (exists: boolean) => void = () => {};
        const user = userEvent.setup();
        render(<App />);
        const card = await screen.findByRole('button', { name: /Harbour/ });
        await act(async () => {});
        vi.mocked(backend.FolderExists).mockImplementation(() => new Promise(resolve => { answer = resolve; }) as never);

        await user.click(card);
        await user.click(screen.getByRole('button', { name: 'From the cloud' }));
        await act(async () => answer(true));

        expect(backend.ScanDirectory).not.toHaveBeenCalled();
    });
});

describe('the main keys', () => {
    it('are shown with the first folder and stay closed', async () => {
        const user = userEvent.setup();
        render(<App />);
        expect(screen.queryByRole('complementary', { name: 'Main keys' })).toBeNull();

        await dropFiles(['/photos']);
        await user.click(await screen.findByRole('button', { name: 'Close the key hints' }));

        expect(backend.CloseKeysHint).toHaveBeenCalledOnce();
        expect(screen.queryByRole('complementary', { name: 'Main keys' })).toBeNull();
    });
});
