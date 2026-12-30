import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { GetAIWeights, GetAppConfig, GetCacheStats, GetImportStats, ListCachedAlbums, OpenFolderInFinder, SaveAppConfig } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { SettingsModal } from './SettingsModal';

vi.mock('../../wailsjs/go/app/App', () => ({
    GetAppConfig: vi.fn(),
    SaveAppConfig: vi.fn(),
    ResetAppConfig: vi.fn(),
    GetCacheStats: vi.fn(),
    ListCachedAlbums: vi.fn(),
    DeleteCachedAlbum: vi.fn(),
    ClearAllCache: vi.fn(),
    GetImportStats: vi.fn(),
    OpenFolderInFinder: vi.fn(),
    GetAIWeights: vi.fn(),
    SetAIWeights: vi.fn(),
}));

vi.mock('../../wailsjs/runtime/runtime', () => ({ EventsOn: vi.fn(() => () => {}) }));

afterEach(cleanup);

describe('SettingsModal imported photos', () => {
    beforeEach(() => {
        vi.mocked(GetAppConfig).mockResolvedValue(app.AppConfig.createFrom({ probe: { OS: 'darwin' } }));
        vi.mocked(GetCacheStats).mockResolvedValue({ totalMB: 0 } as any);
        vi.mocked(ListCachedAlbums).mockResolvedValue([]);
        vi.mocked(GetAIWeights).mockResolvedValue(null as any);
        vi.mocked(GetImportStats).mockResolvedValue(app.ImportStats.createFrom({
            totalBytes: 2048,
            deviceStats: { 'device-serial-1': 2048 },
            devicePaths: { 'device-serial-1': '/cache/imports/device-serial-1' },
        }));
    });

    it('opens the folder of a device and offers no way to delete it', async () => {
        render(<SettingsModal onClose={vi.fn()} />);
        await userEvent.click(await screen.findByRole('button', { name: 'Show in folder' }));
        expect(OpenFolderInFinder).toHaveBeenCalledExactlyOnceWith('/cache/imports/device-serial-1');
        expect(screen.queryByRole('button', { name: 'Clear' })).toBeNull();
        expect(screen.getByRole('button', { name: 'Clear All Cache' })).toBeTruthy();
    });

    it('saves whether the AI engine keeps running', async () => {
        vi.mocked(GetAppConfig).mockResolvedValue(app.AppConfig.createFrom({ aiScoringEnabled: true, probe: { OS: 'darwin' } }));
        render(<SettingsModal onClose={vi.fn()} />);
        const checkbox = await screen.findByRole('checkbox', { name: 'Keep AI Engine Running' });
        expect(checkbox).toHaveProperty('checked', false);
        await userEvent.click(checkbox);
        expect(checkbox).toHaveProperty('checked', true);
        await userEvent.click(screen.getByRole('button', { name: /^Save/ }));
        expect(vi.mocked(SaveAppConfig).mock.lastCall?.[0]).toMatchObject({ keepAIEngineRunning: true });
    });
});
