import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { GetConnectedDevices, GetImportsStatus } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { DeviceImportModal } from './DeviceImportModal';

vi.mock('../../wailsjs/go/app/App', () => ({
    GetConnectedDevices: vi.fn(),
    ImportFromDevice: vi.fn(),
    CheckDeviceDependencies: vi.fn(),
    GetImportsStatus: vi.fn(),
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
