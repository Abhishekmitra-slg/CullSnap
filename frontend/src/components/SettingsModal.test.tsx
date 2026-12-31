import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { GetAIWeights, GetAppConfig, ChooseImportsFolder, GetCacheStats, GetImportsStatus, ListCachedAlbums, OpenFolderInFinder, SaveAppConfig, UseDefaultImportsFolder } from '../../wailsjs/go/app/App';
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
    GetImportsStatus: vi.fn(),
    ChooseImportsFolder: vi.fn(),
    UseDefaultImportsFolder: vi.fn(),
    OpenFolderInFinder: vi.fn(),
    GetAIWeights: vi.fn(),
    SetAIWeights: vi.fn(),
    OpenLog: vi.fn(),
    WatchMetrics: vi.fn(),
}));

vi.mock('../../wailsjs/runtime/runtime', () => ({ EventsOn: vi.fn(() => () => {}) }));

afterEach(cleanup);

const status = (overrides: Partial<app.ImportsStatus> = {}) => app.ImportsStatus.createFrom({
    dir: '/pictures/CullSnap Imports',
    isDefault: true,
    exists: true,
    syncProvider: '',
    problem: '',
    totalBytes: 2048,
    deviceStats: { 'device-serial-1': 2048 },
    devicePaths: { 'device-serial-1': '/pictures/CullSnap Imports/device-serial-1' },
    ...overrides,
});

const chosen = () => status({ dir: '/drive/photos', isDefault: false });

describe('SettingsModal imported photos', () => {
    beforeEach(() => {
        vi.mocked(GetAppConfig).mockResolvedValue(app.AppConfig.createFrom({ probe: { OS: 'windows' } }));
        vi.mocked(GetCacheStats).mockResolvedValue({ totalMB: 0 } as any);
        vi.mocked(ListCachedAlbums).mockResolvedValue([]);
        vi.mocked(GetAIWeights).mockResolvedValue(null as any);
        vi.mocked(GetImportsStatus).mockResolvedValue(status());
    });

    it('opens the folder of a device or all of them and offers no way to delete', async () => {
        render(<SettingsModal onClose={vi.fn()} theme="dark" onOpenAbout={vi.fn()} onThemeChange={vi.fn()} />);
        const [all, device] = await screen.findAllByRole('button', { name: 'Show in folder' });
        await userEvent.click(all);
        await userEvent.click(device);
        expect(vi.mocked(OpenFolderInFinder).mock.calls).toEqual([
            ['/pictures/CullSnap Imports'],
            ['/pictures/CullSnap Imports/device-serial-1'],
        ]);
        expect(screen.queryByRole('button', { name: 'Clear' })).toBeNull();
        expect(screen.queryByRole('button', { name: 'Use default' })).toBeNull();
        expect(screen.queryByText(/syncs to/)).toBeNull();
    });

    it('changes the folder at once and goes back to the default', async () => {
        vi.mocked(ChooseImportsFolder).mockResolvedValue(chosen());
        vi.mocked(UseDefaultImportsFolder).mockResolvedValue(status());
        render(<SettingsModal onClose={vi.fn()} theme="dark" onOpenAbout={vi.fn()} onThemeChange={vi.fn()} />);
        await screen.findByText('/pictures/CullSnap Imports');

        await userEvent.click(screen.getByRole('button', { name: 'Change…' }));
        expect(await screen.findByText('/drive/photos')).toBeTruthy();

        await userEvent.click(screen.getByRole('button', { name: 'Use default' }));
        expect(await screen.findByText('/pictures/CullSnap Imports')).toBeTruthy();
    });

    it('shows the sync note and the problem, without a button for a folder that is missing', async () => {
        vi.mocked(GetImportsStatus).mockResolvedValue(status({
            exists: false, syncProvider: 'OneDrive', problem: 'The folder is not available.', deviceStats: {}, devicePaths: {}, totalBytes: 0,
        }));
        render(<SettingsModal onClose={vi.fn()} theme="dark" onOpenAbout={vi.fn()} onThemeChange={vi.fn()} />);
        expect(await screen.findByText('This folder syncs to OneDrive')).toBeTruthy();
        expect(screen.getByRole('alert').textContent).toBe('The folder is not available.');
        expect(screen.queryByRole('button', { name: 'Show in folder' })).toBeNull();
    });

    it('warns about earlier imports in the cache and opens their folder', async () => {
        vi.mocked(GetImportsStatus).mockResolvedValue(status({
            deviceStats: {}, devicePaths: {}, totalBytes: 0, earlierDirs: ['/cache/thumbs/imports'],
        }));
        render(<SettingsModal onClose={vi.fn()} theme="dark" onOpenAbout={vi.fn()} onThemeChange={vi.fn()} />);
        expect(await screen.findByText(/can delete them, so keep a copy elsewhere/)).toBeTruthy();
        expect(screen.queryByText('No imported photos yet')).toBeNull();
        await userEvent.click(screen.getByRole('button', { name: 'Show earlier imports' }));
        expect(OpenFolderInFinder).toHaveBeenLastCalledWith('/cache/thumbs/imports');
    });

    it('shows why a folder was refused', async () => {
        vi.mocked(ChooseImportsFolder).mockRejectedValue('That folder cannot be used');
        render(<SettingsModal onClose={vi.fn()} theme="dark" onOpenAbout={vi.fn()} onThemeChange={vi.fn()} />);
        await userEvent.click(await screen.findByRole('button', { name: 'Change…' }));
        expect((await screen.findByRole('alert')).textContent).toBe('That folder cannot be used');
    });

    it('saves whether the AI engine keeps running', async () => {
        vi.mocked(GetAppConfig).mockResolvedValue(app.AppConfig.createFrom({ aiScoringEnabled: true, probe: { OS: 'darwin' } }));
        render(<SettingsModal onClose={vi.fn()} theme="dark" onOpenAbout={vi.fn()} onThemeChange={vi.fn()} />);
        const checkbox = await screen.findByRole('checkbox', { name: 'Keep AI Engine Running' });
        expect(checkbox).toHaveProperty('checked', false);
        await userEvent.click(checkbox);
        expect(checkbox).toHaveProperty('checked', true);
        await userEvent.click(screen.getByRole('button', { name: /^Save/ }));
        expect(vi.mocked(SaveAppConfig).mock.lastCall?.[0]).toMatchObject({ keepAIEngineRunning: true });
    });
});

describe('SettingsModal appearance', () => {
    beforeEach(() => {
        vi.mocked(GetAppConfig).mockResolvedValue(app.AppConfig.createFrom({ probe: { OS: 'windows' } }));
        vi.mocked(GetCacheStats).mockResolvedValue({ totalMB: 0 } as any);
        vi.mocked(ListCachedAlbums).mockResolvedValue([]);
        vi.mocked(GetAIWeights).mockResolvedValue(null as any);
        vi.mocked(GetImportsStatus).mockResolvedValue(status());
    });

    it('offers the themes and reports the choice at once', async () => {
        const onThemeChange = vi.fn();
        const user = userEvent.setup();
        render(<SettingsModal onClose={vi.fn()} theme="dark" onOpenAbout={vi.fn()} onThemeChange={onThemeChange} />);

        await user.click(await screen.findByRole('combobox', { name: 'Theme' }));
        await user.click(await screen.findByRole('option', { name: 'Follow system' }));

        expect(onThemeChange).toHaveBeenCalledWith('system');
        expect(SaveAppConfig).not.toHaveBeenCalled();
    });
});
