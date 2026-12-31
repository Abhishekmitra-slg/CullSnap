import { useState } from 'react';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { app, cloudsource, device } from '../../wailsjs/go/models';
import { emit, reset } from '../hooks/fakeRuntime';
import { ToastRegion } from '../ui/Toast/ToastRegion';
import { AddSheet, type AddTab } from './AddSheet';
import { CloudResultDialog } from './CloudResultDialog';
import { useImports } from './useImports';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

const openDir = vi.fn();
const onClose = vi.fn();

// The sheet and what outlives it, as the main screen puts them together.
function Screen({ tab, os = 'darwin' }: { tab: AddTab; os?: string }) {
    const imports = useImports(openDir);
    const [asked, setAsked] = useState({ tab });
    return (
        <>
            <AddSheet
                asked={asked}
                os={os}
                importing={imports.importing}
                downloading={imports.downloading}
                onChooseFolder={vi.fn()}
                onImport={imports.startImport}
                onDownload={imports.startDownload}
                onClose={onClose}
            />
            {imports.shownResult && (
                <CloudResultDialog
                    result={imports.shownResult} onOpen={openDir}
                    onRetry={() => imports.retry(imports.shownResult!)} onClose={imports.closeResult}
                />
            )}
            <button onClick={() => setAsked({ tab: 'device' })}>ask for the device tab</button>
            <ToastRegion />
        </>
    );
}

const status = (more: object = {}) => app.ImportsStatus.createFrom({ dir: '/pictures/CullSnap Imports', ...more });
const source = (isConnected: boolean) => cloudsource.CloudSourceStatus.createFrom({
    providerID: 'icloud', displayName: 'iCloud Photos', isAvailable: true, isConnected,
});
const send = (name: string, data: object) => act(async () => { emit(name, data); });

beforeEach(() => {
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockResolvedValue(undefined);
    vi.mocked(backend.GetConnectedDevices).mockResolvedValue([device.Device.createFrom({ name: 'Camera', serial: 'S1', type: 'storage' })]);
    vi.mocked(backend.GetImportsStatus).mockResolvedValue(status());
    vi.mocked(backend.ImportFromDevice).mockReturnValue(new Promise(() => {}));
    vi.mocked(backend.GetCloudSources).mockResolvedValue([source(true)]);
    vi.mocked(backend.ListCloudAlbums).mockResolvedValue([cloudsource.Album.createFrom({ id: 'a1', title: 'Harbour', mediaCount: 3 })]);
    vi.mocked(backend.MirrorCloudAlbum).mockReturnValue(new Promise(() => {}));
});

afterEach(() => {
    cleanup();
    reset();
    vi.resetAllMocks();
});

describe('device imports', () => {
    it('says where photos are saved, with the sync note and the problem', async () => {
        vi.mocked(backend.GetImportsStatus).mockResolvedValue(status({ syncProvider: 'OneDrive', problem: 'Not available.' }));
        render(<Screen tab="device" />);

        expect(await screen.findByText('Photos are saved to /pictures/CullSnap Imports')).toBeTruthy();
        expect(screen.getByText('This folder syncs to OneDrive')).toBeTruthy();
        expect(screen.getByRole('alert').textContent).toBe('Not available.');
    });

    const startImport = async () => {
        const user = userEvent.setup();
        render(<Screen tab="device" />);
        await user.click(await screen.findByRole('button', { name: 'Import Photos' }));
        return user;
    };

    it('closes the sheet once the import has started, and offers the folder at the end', async () => {
        const user = await startImport();
        expect(backend.ImportFromDevice).toHaveBeenCalledWith('S1');
        expect(onClose).toHaveBeenCalledOnce();

        await send('device-import-complete', { serial: 'S1', count: 2, path: '/pictures/S1' });
        await screen.findByText('2 files imported');
        await user.click(screen.getByRole('button', { name: 'Open' }));
        expect(openDir).toHaveBeenCalledWith('/pictures/S1');
    });

    it.each([
        [0, 'No photos were saved.'],
        [1, '1 photo from this device is saved.'],
        [12, '12 photos from this device are saved.'],
    ])('words a cancel after %i photos, and warns against deleting from the device', async (count, saved) => {
        await startImport();
        await send('device-import-cancelled', { serial: 'S1', count, path: '/pictures/S1' });

        await screen.findByText('Import cancelled');
        expect(screen.getByText(`${saved} Do not delete photos from the device until an import has finished.`)).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Open' }) === null).toBe(count === 0);
    });

    it('says why an import failed, and keeps what was saved in reach', async () => {
        await startImport();
        await send('device-import-error', { serial: 'S1', error: 'the cable was pulled', count: 3, path: '/pictures/S1' });

        await screen.findByText('Import failed');
        expect(screen.getByText(/the cable was pulled 3 photos from this device are saved/)).toBeTruthy();
        expect(screen.getByRole('button', { name: 'Open' })).toBeTruthy();
    });

    it('says why an import could not start', async () => {
        vi.mocked(backend.ImportFromDevice).mockRejectedValue('CullSnap is closing');
        await startImport();

        await screen.findByText('Import failed');
        expect(screen.getByText('CullSnap is closing')).toBeTruthy();
    });

    it('has no device tab where devices can’t be read', () => {
        render(<Screen tab="folder" os="freebsd" />);
        expect(screen.queryByRole('tab', { name: 'Device' })).toBeNull();
    });

    it('shows the device tab that was asked for before the system is known', async () => {
        render(<Screen tab="device" os="" />);
        expect(screen.getByRole('tab', { name: 'Device', selected: true })).toBeTruthy();
        await waitFor(() => expect(backend.GetConnectedDevices).toHaveBeenCalled());
    });

    it('goes to a tab that is asked for while it is open', async () => {
        const user = userEvent.setup();
        render(<Screen tab="folder" />);

        await user.click(screen.getByRole('button', { name: 'ask for the device tab', hidden: true }));

        expect(screen.getByRole('tab', { name: 'Device', selected: true })).toBeTruthy();
    });

    it('loads a tab only when it is shown', async () => {
        const user = userEvent.setup();
        render(<Screen tab="folder" />);
        expect(backend.GetConnectedDevices).not.toHaveBeenCalled();
        expect(backend.GetCloudSources).not.toHaveBeenCalled();

        await user.click(screen.getByRole('tab', { name: 'Cloud' }));
        await waitFor(() => expect(backend.GetCloudSources).toHaveBeenCalled());
    });
});

describe('cloud downloads', () => {
    const startDownload = async () => {
        const user = userEvent.setup();
        render(<Screen tab="cloud" />);
        await user.click(await screen.findByRole('button', { name: 'Browse' }));
        await user.click(await screen.findByRole('button', { name: 'Download Harbour' }));
        return user;
    };
    const result = (more: object) => ({
        provider: 'icloud', albumID: 'a1', albumTitle: 'Harbour', path: '/cloud/harbour', succeeded: 3, skipped: 0, stopped: false, failed: 0, total: 3, errors: [], ...more,
    });

    it('closes the sheet once the download has started, and offers the photos at the end', async () => {
        const user = await startDownload();
        expect(backend.MirrorCloudAlbum).toHaveBeenCalledWith('icloud', 'a1', 'Harbour');
        expect(onClose).toHaveBeenCalledOnce();

        await send('cloud-download-result', result({}));
        await screen.findByText('Downloaded 3 photos from “Harbour”');
        await user.click(screen.getByRole('button', { name: 'Open' }));
        expect(openDir).toHaveBeenCalledWith('/cloud/harbour');
    });

    it.each([
        [{ succeeded: 2, skipped: 1, failed: 4 }, '3 photos from “Harbour” are here.', true],
        [{ succeeded: 1, skipped: 0 }, '1 photo from “Harbour” is here.', true],
        [{ succeeded: 0, skipped: 0 }, 'No photos were saved.', false],
    ])('says that a download was stopped halfway, with %o', async (counts, detail, canOpen) => {
        await startDownload();
        await send('cloud-download-result', result({ total: 100, stopped: true, ...counts }));

        await screen.findByText('Download stopped');
        expect(screen.getByText(detail)).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Open' }) !== null).toBe(canOpen);
        expect(screen.queryByRole('button', { name: 'Show what failed' })).toBeNull();
    });

    it('counts photos that were already there, and opens them when others fail', async () => {
        const user = await startDownload();
        await send('cloud-download-result', result({
            succeeded: 0, skipped: 97, failed: 3, total: 100, errors: [{ filename: 'IMG_9.HEIC', reason: 'timeout' }],
        }));

        await user.click(await screen.findByRole('button', { name: 'Show what failed' }));
        const dialog = await screen.findByRole('dialog', { name: '3 of 100 files not downloaded' });
        expect(dialog.textContent).toContain('97 came through');
        expect(dialog.textContent).not.toContain('Restarting Photos');
        await user.click(screen.getByRole('button', { name: 'Open the others' }));
        expect(openDir).toHaveBeenCalledWith('/cloud/harbour');
    });

    it('keeps the warning of a failed import when a download ends', async () => {
        await startDownload();
        await send('device-import-error', { serial: 'S1', error: 'the cable was pulled', count: 0 });
        await screen.findByText('Import failed');

        await send('cloud-download-result', result({}));

        await screen.findByText('Downloaded 3 photos from “Harbour”');
        expect(screen.getByText('Import failed')).toBeTruthy();
    });

    it('tries a failed download again, from the list and from the notice', async () => {
        const user = await startDownload();
        await send('cloud-download-result', result({
            succeeded: 2, failed: 1, errors: [{ filename: 'IMG_9.HEIC', reason: 'timeout' }],
        }));
        await user.click(await screen.findByRole('button', { name: 'Show what failed' }));
        vi.mocked(backend.MirrorCloudAlbum).mockRejectedValueOnce('the disk is full');
        await user.click(screen.getByRole('button', { name: 'Try again' }));

        await screen.findByText('Could not download “Harbour”');
        await user.click(screen.getByRole('button', { name: 'Try again' }));
        expect(backend.MirrorCloudAlbum).toHaveBeenCalledTimes(3);
        expect(backend.MirrorCloudAlbum).toHaveBeenLastCalledWith('icloud', 'a1', 'Harbour');
    });

    it('lists what failed and what helps', async () => {
        const user = await startDownload();
        await send('cloud-download-result', result({
            succeeded: 2, failed: 1, errors: [{ filename: 'IMG_9.HEIC', reason: 'not_local' }],
        }));

        await user.click(await screen.findByRole('button', { name: 'Show what failed' }));
        const dialog = await screen.findByRole('dialog', { name: '1 of 3 files not downloaded' });
        expect(dialog.textContent).toContain('IMG_9.HEIC');
        expect(dialog.textContent).toContain('Download Originals to this Mac');
    });

    it.each([
        ['context canceled', 'Download stopped'],
        ['PERMISSION_DENIED: no', 'Could not download “Harbour”'],
        ['the disk is full', 'Could not download “Harbour”'],
    ])('says what became of a download that ended with %s', async (error, title) => {
        vi.mocked(backend.MirrorCloudAlbum).mockRejectedValue(error);
        await startDownload();

        expect(await screen.findByText(title)).toBeTruthy();
    });

    it('tells how to give the permission that macOS refused', async () => {
        vi.mocked(backend.ListCloudAlbums).mockRejectedValue('PERMISSION_DENIED: Photos');
        const user = userEvent.setup();
        render(<Screen tab="cloud" />);
        await user.click(await screen.findByRole('button', { name: 'Browse' }));

        expect((await screen.findByRole('alert')).textContent).toContain('Automation');
        await user.click(screen.getByRole('button', { name: 'Try again' }));
        expect(backend.ListCloudAlbums).toHaveBeenCalledTimes(2);
    });

    it('signs in, then shows the albums', async () => {
        vi.mocked(backend.GetCloudSources).mockResolvedValueOnce([source(false)]);
        const user = userEvent.setup();
        render(<Screen tab="cloud" />);
        await user.click(await screen.findByRole('button', { name: 'Connect' }));
        expect(backend.AuthenticateCloudSource).toHaveBeenCalledWith('icloud');

        await send('cloud-auth-complete', { provider: 'icloud' });
        expect(await screen.findByText('Harbour')).toBeTruthy();
    });

    it('shows how to use Image Capture for an iPhone on a Mac, and starts no import', async () => {
        vi.mocked(backend.GetConnectedDevices).mockResolvedValue([device.Device.createFrom({ name: 'iPhone', serial: 'P1', type: 'iphone' })]);
        vi.mocked(backend.OpenImageCapture).mockResolvedValue();
        render(<Screen tab="device" />);

        await userEvent.click(await screen.findByRole('button', { name: 'Open Image Capture' }));

        expect(backend.OpenImageCapture).toHaveBeenCalledWith('P1');
        expect(screen.getByText(/Download All/)).toBeTruthy();
        expect(screen.queryByRole('button', { name: 'Import Photos' })).toBeNull();
    });
});
