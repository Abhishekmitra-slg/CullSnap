import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../wailsjs/go/app/App';
import { model } from '../wailsjs/go/models';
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
    vi.mocked(backend.SelectExportDirectory).mockResolvedValue('/exports');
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
        await waitFor(() => expect(backend.ToggleSelection).toHaveBeenCalledWith('/photos/a.jpg', '/photos', true));
        expect(backend.SetPhotoRating).toHaveBeenCalledWith('/photos/a.jpg', 3);
    });

    it('do nothing while the export folder name is typed', async () => {
        const user = await openFolder();
        press('s');
        await user.click(screen.getByRole('button', { name: 'Export (1)' }));
        const name = await screen.findByRole('textbox');
        await user.clear(name);
        await user.type(name, 'as 123');

        expect((name as HTMLInputElement).value).toBe('as 123');
        expect(backend.ToggleSelection).toHaveBeenCalledOnce();
        expect(backend.SetPhotoRating).not.toHaveBeenCalled();
    });

    it('do nothing while a dialog is open', async () => {
        await openFolder();
        press(',', { metaKey: true });
        await screen.findByRole('dialog', { name: 'Settings' });
        press('s');
        press('5');

        expect(backend.ToggleSelection).not.toHaveBeenCalled();
        expect(backend.SetPhotoRating).not.toHaveBeenCalled();
    });

    it('ignore combinations that belong to the system', async () => {
        await openFolder();
        press('s', { metaKey: true });
        press('1', { ctrlKey: true });

        expect(backend.ToggleSelection).not.toHaveBeenCalled();
        expect(backend.SetPhotoRating).not.toHaveBeenCalled();
    });
});
