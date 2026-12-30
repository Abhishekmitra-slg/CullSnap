import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CancelImport, GetConnectedDevices, ImportFromDevice, GetImportsStatus } from '../../wailsjs/go/app/App';
import { app, device } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { DeviceImportModal } from './DeviceImportModal';

vi.mock('../../wailsjs/go/app/App', () => ({
    GetConnectedDevices: vi.fn(),
    ImportFromDevice: vi.fn(),
    CheckDeviceDependencies: vi.fn(),
    GetImportsStatus: vi.fn(),
    CancelImport: vi.fn(),
}));

vi.mock('../../wailsjs/runtime/runtime', () => ({
    EventsOn: vi.fn(),
    EventsOff: vi.fn(),
    ClipboardSetText: vi.fn(),
}));

afterEach(cleanup);

describe('DeviceImportModal imports folder', () => {
    beforeEach(() => {
        vi.mocked(GetConnectedDevices).mockResolvedValue([]);
    });

    it('says where photos are saved', async () => {
        vi.mocked(GetImportsStatus).mockResolvedValue(app.ImportsStatus.createFrom({ dir: '/pictures/CullSnap Imports' }));
        render(<DeviceImportModal onClose={vi.fn()} onLoadDir={vi.fn()} />);
        expect(await screen.findByText('Photos are saved to /pictures/CullSnap Imports')).toBeTruthy();
        expect(screen.queryByText(/syncs to/)).toBeNull();
        expect(screen.queryByRole('alert')).toBeNull();
    });

    it('shows the sync note and the problem', async () => {
        vi.mocked(GetImportsStatus).mockResolvedValue(app.ImportsStatus.createFrom({
            dir: '/drive/photos', syncProvider: 'OneDrive', problem: 'The folder is not available.',
        }));
        render(<DeviceImportModal onClose={vi.fn()} onLoadDir={vi.fn()} />);
        expect(await screen.findByText('This folder syncs to OneDrive')).toBeTruthy();
        expect(screen.getByRole('alert').textContent).toBe('The folder is not available.');
    });
});

describe('DeviceImportModal cancel', () => {
    const onLoadDir = vi.fn();

    beforeEach(() => {
        vi.clearAllMocks();
        vi.mocked(GetConnectedDevices).mockResolvedValue([device.Device.createFrom({ name: 'Camera', serial: 'S1', type: 'camera' })]);
        vi.mocked(GetImportsStatus).mockResolvedValue(app.ImportsStatus.createFrom({ dir: '/pictures' }));
        vi.mocked(ImportFromDevice).mockReturnValue(new Promise(() => {}));
        vi.mocked(CancelImport).mockResolvedValue();
    });

    const emit = (name: string, data: object) => {
        const handler = vi.mocked(EventsOn).mock.calls.filter(([event]) => event === name).at(-1)![1];
        act(() => handler({ serial: 'S1', ...data }));
    };

    const startImport = async () => {
        render(<DeviceImportModal onClose={vi.fn()} onLoadDir={onLoadDir} />);
        fireEvent.click(await screen.findByRole('button', { name: 'Import Photos' }));
    };

    const cancel = async () => {
        await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Cancel' })); });
    };

    const button = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;

    it('waits for the import to end, then offers the folder and a new import', async () => {
        await startImport();
        await cancel();
        expect(CancelImport).toHaveBeenCalledWith('S1');
        expect(button('Cancelling…').disabled).toBe(true);

        emit('device-import-cancelled', { count: 12, path: '/pictures/S1' });
        expect(screen.getByRole('status').textContent).toBe('Import cancelled. 12 photos from this device are saved. Do not delete photos from the device until an import has finished.');
        expect(screen.queryByRole('button', { name: 'Cancelling…' })).toBeNull();
        fireEvent.click(button('Open in CullSnap'));
        expect(onLoadDir).toHaveBeenCalledWith('/pictures/S1');

        fireEvent.click(button('Import Photos'));
        expect(ImportFromDevice).toHaveBeenCalledTimes(2);
        expect(screen.queryByRole('status')).toBeNull();
        expect(button('Cancel').disabled).toBe(false);
    });

    it.each([
        [0, 'Import cancelled. No photos were saved. Do not delete photos from the device until an import has finished.'],
        [1, 'Import cancelled. 1 photo from this device is saved. Do not delete photos from the device until an import has finished.'],
    ])('words a cancel after %i photos', async (count, message) => {
        await startImport();
        await cancel();
        emit('device-import-cancelled', { count, path: '/pictures/S1' });
        expect(screen.getByRole('status').textContent).toBe(message);
        expect(screen.queryByRole('button', { name: 'Open in CullSnap' }) === null).toBe(count === 0);
    });

    it('can try again when the cancel fails', async () => {
        vi.mocked(CancelImport).mockRejectedValueOnce('no connection');
        await startImport();
        await cancel();
        expect(screen.getByText('Could not cancel the import: no connection')).toBeTruthy();
        expect(button('Cancel').disabled).toBe(false);

        await cancel();
        expect(CancelImport).toHaveBeenCalledTimes(2);
        expect(screen.queryByText(/Could not cancel/)).toBeNull();
    });

    it('shows the result of an import that finished anyway', async () => {
        await startImport();
        await cancel();
        emit('device-import-complete', { count: 3, path: '/pictures/S1' });
        expect(screen.getByText('3 files imported')).toBeTruthy();
        expect(screen.queryByText(/Import cancelled/)).toBeNull();
    });
});
