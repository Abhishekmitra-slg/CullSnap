import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../wailsjs/go/app/App';
import { model } from '../wailsjs/go/models';
import * as runtime from '../wailsjs/runtime/runtime';
import App from './App';

vi.mock('../wailsjs/go/app/App');
vi.mock('../wailsjs/runtime/runtime');

const photo = (path: string) => model.Photo.createFrom({ Path: path, ThumbnailPath: '', TrimStart: 0, TrimEnd: 0 });
const handlers = new Map<string, (data: unknown) => void>();
const emit = (name: string, data: unknown) => act(() => { handlers.get(name)?.(data); });
const scanId = (call: number) => vi.mocked(backend.ScanDirectory).mock.calls[call][1];

beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        unobserve() {}
        disconnect() {}
    });
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockResolvedValue(undefined);
    vi.mocked(backend.SelectDirectory).mockResolvedValueOnce('/first').mockResolvedValue('/second');
    handlers.clear();
    vi.mocked(runtime.EventsOn).mockImplementation((name, handler) => {
        handlers.set(name, handler);
        return () => {};
    });
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});

async function openFolder(user: ReturnType<typeof userEvent.setup>) {
    // The button in the empty grid is only there until a folder is open.
    const button = screen.queryByRole('button', { name: 'Open Folder' });
    if (button) {
        await user.click(button);
        return;
    }
    await user.click(screen.getByRole('button', { name: 'Add photos' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Folder…' }));
}

describe('opening a second folder during a scan', () => {
    it('gives every scan its own id and ignores what the first one still sends', async () => {
        let finishFirst: (photos: model.Photo[]) => void = () => {};
        vi.mocked(backend.ScanDirectory)
            .mockReturnValueOnce(new Promise(resolve => { finishFirst = resolve; }))
            .mockResolvedValue([photo('/second/b.jpg')]);
        const user = userEvent.setup();
        render(<App />);

        await openFolder(user);
        await openFolder(user);
        await waitFor(() => expect(backend.PreloadThumbnailsForPhotos).toHaveBeenCalled());
        expect(scanId(1)).not.toBe(scanId(0));

        emit('scan-batch', { scanId: scanId(0), photos: [photo('/first/late.jpg')] });
        emit('scan-complete', { scanId: scanId(0), total: 1, unreadable: 3 });
        await act(async () => { finishFirst([photo('/first/a.jpg')]); });

        expect(screen.queryByText(/could not be read/)).toBeNull();
        expect(backend.GetSelections).not.toHaveBeenCalledWith('/first');
        const thumbnailed = vi.mocked(backend.PreloadThumbnailsForPhotos).mock.calls.flatMap(call => call[0].map(p => p.Path));
        expect(thumbnailed).toEqual(['/second/b.jpg']);
    });

    it('keeps its selection when a call of the first one fails late', async () => {
        let failFirst: (reason: Error) => void = () => {};
        vi.mocked(backend.ScanDirectory)
            .mockResolvedValueOnce([photo('/first/a.jpg')])
            .mockResolvedValue([photo('/second/b.jpg')]);
        vi.mocked(backend.GetSelections)
            .mockReturnValueOnce(new Promise((_, reject) => { failFirst = reject; }))
            .mockResolvedValue({ '/second/b.jpg': true });
        const user = userEvent.setup();
        render(<App />);

        await openFolder(user);
        await waitFor(() => expect(backend.GetSelections).toHaveBeenCalledWith('/first'));
        await openFolder(user);
        await screen.findByRole('button', { name: 'Export (1)' });
        await act(async () => { failFirst(new Error('database is busy')); });

        expect(screen.getByRole('button', { name: 'Export (1)' })).toBeTruthy();
    });

    it('saves a pick under the folder of the photo on screen', async () => {
        vi.mocked(backend.ScanDirectory)
            .mockResolvedValueOnce([photo('/first/a.jpg')])
            .mockReturnValue(new Promise(() => {}) as never);
        const user = userEvent.setup();
        render(<App />);

        await openFolder(user);
        await waitFor(() => expect(backend.PreloadThumbnailsForPhotos).toHaveBeenCalled());
        await openFolder(user);
        await waitFor(() => expect(backend.ScanDirectory).toHaveBeenCalledTimes(2));
        fireEvent.keyDown(window, { key: 's' });

        expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/first/a.jpg'], '/first', 'pick');
    });

    it('picks a photo of the new list while its marks still load', async () => {
        vi.mocked(backend.ScanDirectory)
            .mockResolvedValueOnce([photo('/first/a.jpg')])
            .mockResolvedValue([photo('/second/b.jpg')]);
        vi.mocked(backend.GetSelections)
            .mockResolvedValueOnce({})
            .mockReturnValue(new Promise(() => {}) as never);
        const user = userEvent.setup();
        render(<App />);

        await openFolder(user);
        await waitFor(() => expect(backend.PreloadThumbnailsForPhotos).toHaveBeenCalled());
        await openFolder(user);
        await waitFor(() => expect(backend.GetSelections).toHaveBeenCalledWith('/second'));
        fireEvent.keyDown(window, { key: 's' });

        expect(backend.SetPhotoFlags).toHaveBeenCalledTimes(1);
        expect(backend.SetPhotoFlags).toHaveBeenCalledWith(['/second/b.jpg'], '/second', 'pick');
    });

    it('says how much of a folder could not be read', async () => {
        vi.mocked(backend.ScanDirectory).mockImplementation(async (_dir, id) => {
            handlers.get('scan-complete')?.({ scanId: id, total: 1, unreadable: 2 });
            return [photo('/first/a.jpg')];
        });
        const user = userEvent.setup();
        render(<App />);

        await openFolder(user);

        expect(await screen.findByText('2 folders or files could not be read and are not shown.')).toBeTruthy();
    });
});
