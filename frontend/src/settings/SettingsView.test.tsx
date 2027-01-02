import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {AppConfig, ImportsStatus} from '../backend';
import { NOT_OFFERED, search, SECTIONS, SETTINGS, type SectionId } from './settings';
import { SettingsView } from './SettingsView';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => ({ EventsOn: vi.fn(() => () => {}) }));

const status = (overrides: Partial<ImportsStatus> = {}) => ImportsStatus.createFrom({
    dir: '/pictures/CullSnap Imports', isDefault: true, exists: true, syncProvider: '', problem: '', totalBytes: 2048,
    deviceStats: { 'device-serial-1': 2048 },
    devicePaths: { 'device-serial-1': '/pictures/CullSnap Imports/device-serial-1' },
    ...overrides,
});

// What the backend holds; SetSetting changes it, as the real one does.
let stored: Record<string, unknown>;

beforeEach(() => {
    stored = { autoUpdate: 'notify', ratingsInXMP: true, useNativeSips: true, maxCloudCacheMB: 10240, maxConnections: 20,
        thumbnailWorkers: 4, scannerWorkers: 2, exportSidecars: true, probe: { OS: 'windows' } };
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    vi.mocked(backend.GetAppConfig).mockImplementation(async () => AppConfig.createFrom(stored));
    vi.mocked(backend.SetSetting).mockImplementation(async (key, value) => {
        const parsed = typeof stored[key] === 'number' ? Number(value) : typeof stored[key] === 'string' ? value : value === 'true';
        stored = { ...stored, [key]: parsed };
    });
    vi.mocked(backend.GetImportsStatus).mockResolvedValue(status());
    vi.mocked(backend.GetCacheStats).mockResolvedValue({ totalBytes: 0, albumCount: 0, limitBytes: 0 } as never);
    vi.mocked(backend.ListCachedAlbums).mockResolvedValue([]);
});

afterEach(cleanup);

function show(section: SectionId = 'general') {
    const props = {
        theme: 'dark' as const, onThemeChange: vi.fn(), cellSize: 172, onCellSize: vi.fn(), pairs: true, onPairs: vi.fn(), advance: false, onAdvance: vi.fn(), strip: false, onStrip: vi.fn(), canvas: 'theme' as const, onCanvas: vi.fn(), onOpenAbout: vi.fn(), onOpenWhatsNew: vi.fn(),
        setupAIOpen: false, onSetUpAI: vi.fn(), onClose: vi.fn(),
    };
    render(<SettingsView initialSection={section} {...props} />);
    return { ...props, user: userEvent.setup() };
}

describe('the assistants', () => {
    it('have no page, overview line or search hit where the backend refuses', async () => {
        vi.mocked(backend.GetAgents).mockRejectedValue(new Error('assistants are off'));
        const { user } = show('ai');
        await screen.findByRole('button', {name: /^Use and cost/});
        expect(screen.queryByRole('button', {name: /^Assistants/})).toBeNull();
        await user.type(screen.getByRole('searchbox'), 'codex');
        expect(await screen.findByText(/No setting matches/)).toBeTruthy();
    });

    it('have a page and an overview line where it has them', async () => {
        vi.mocked(backend.GetAgents).mockResolvedValue([]);
        show('ai');
        expect(await screen.findByRole('button', {name: 'Assistants'})).toBeTruthy();
        expect(await screen.findByRole('button', {name: /^Assistants ?none added$/})).toBeTruthy();
    });
});

describe('the list of settings', () => {
    it('has every value of AppConfig exactly once', () => {
        const listed = SETTINGS.flatMap(setting => 'key' in setting ? [setting.key] : []);
        const all = [...listed, ...Object.keys(NOT_OFFERED)].sort();
        expect(new Set(all).size).toBe(all.length);
        expect(all).toEqual(Object.keys(AppConfig.createFrom({ probe: {} })).sort());
    });

    it('has ids and sections that exist', () => {
        const ids = SETTINGS.map(setting => setting.id);
        expect(new Set(ids).size).toBe(ids.length);
        const sections = new Set(SECTIONS.map(section => section.id));
        expect(SETTINGS.filter(setting => !sections.has(setting.section))).toEqual([]);
    });

    it.each([
        ['ratings lightroom', ['ratingsInXMP']],
        ['CHANGELOG', ['whatsNew']],
        ['export raw', ['exportRAW']],
        ['nothing like this', []],
    ])('finds %s', (query, ids) => {
        expect(search(SETTINGS, query).map(setting => setting.id)).toEqual(ids);
    });
});

describe('SettingsView', () => {
    it('saves a change at once and says so', async () => {
        const { user } = show();
        const box = await screen.findByRole('checkbox', { name: 'Save star ratings beside the photos' });

        await user.click(box);

        expect(backend.SetSetting).toHaveBeenCalledWith('ratingsInXMP', 'false');
        expect(await screen.findByText('Saved')).toBeTruthy();
        expect(box).toHaveProperty('checked', false);
    });

    it('goes back to the old value and says why when saving fails', async () => {
        vi.mocked(backend.SetSetting).mockRejectedValue('the disk is full');
        const { user } = show();
        const box = await screen.findByRole('checkbox', { name: 'Save star ratings beside the photos' });

        await user.click(box);

        expect((await screen.findByRole('alert')).textContent).toBe('Not saved: the disk is full');
        expect(box).toHaveProperty('checked', true);
    });

    it('searches all sections', async () => {
        const { user } = show();
        await screen.findByRole('checkbox', { name: 'Save star ratings beside the photos' });

        await user.type(screen.getByRole('searchbox', { name: 'Search settings' }), 'workers');

        expect(screen.getByRole('slider', { name: 'Thumbnail workers' })).toBeTruthy();
        expect(screen.getByRole('slider', { name: 'Scanner workers' })).toBeTruthy();
        expect(screen.queryByRole('checkbox', { name: 'Save star ratings beside the photos' })).toBeNull();
    });

    it('clears the search with Escape before it closes', async () => {
        const { user, onClose } = show();
        const box = screen.getByRole('searchbox', { name: 'Search settings' });
        await user.type(box, 'raw{Escape}');
        expect(box).toHaveProperty('value', '');
        expect(onClose).not.toHaveBeenCalled();
        await user.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledOnce();
    });

    it.each([['picking from it'], ['Escape']])('closes with Escape after the theme list was closed by %s', async how => {
        const { user, onClose } = show('appearance');
        await user.click(await screen.findByRole('combobox', { name: 'Theme' }));
        await screen.findByRole('listbox');
        if (how === 'Escape') await user.keyboard('{Escape}');
        else await user.click(screen.getByRole('option', { name: 'Follow system' }));
        await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
        expect(onClose).not.toHaveBeenCalled();

        await user.keyboard('{Escape}');

        expect(onClose).toHaveBeenCalledTimes(1);
    });

    // Token use opens over the settings. It is on top, so Escape is its own.
    it('leaves Escape to an open panel', async () => {
        const user = userEvent.setup();
        const panel = document.body.appendChild(document.createElement('div'));
        panel.setAttribute('data-popover', '');
        const { onClose } = show();
        await user.keyboard('{Escape}');
        expect(onClose).not.toHaveBeenCalled();

        panel.remove();
        await user.keyboard('{Escape}');
        expect(onClose).toHaveBeenCalledOnce();
    });

    it('leaves Escape to an open theme list', async () => {
        const { user, onClose } = show('appearance');
        await user.click(await screen.findByRole('combobox', { name: 'Theme' }));
        await screen.findByRole('listbox');

        await user.keyboard('{Escape}');

        expect(onClose).not.toHaveBeenCalled();
    });

    const loaded = (recognizer: boolean) => [{ name: 'detector', available: true }, { name: 'recognizer', available: recognizer }];

    it.each([
        ['every model loads', { hasModels: true, ready: true, plugins: loaded(true) }, 0],
        // Photos can still be scored, but the download replaces the damaged file.
        ['one model is damaged', { hasModels: true, ready: true, plugins: loaded(false) }, 1],
        ['there are no models', { hasModels: false, ready: false, plugins: loaded(false) }, 1],
    ])('offers the model download when needed: %s', async (_, found, offered) => {
        vi.mocked(backend.GetAIScoringStatus).mockResolvedValue(found as never);
        stored = { ...stored, aiScoringEnabled: true };
        show('aiAnalysis');

        await screen.findByRole('heading', { name: 'Face and sharpness models' });
        await waitFor(() => expect(screen.queryAllByRole('button', { name: 'Download models' })).toHaveLength(offered));
    });

    it('says how much is still to download, which is only what is missing', async () => {
        vi.mocked(backend.GetAIScoringStatus).mockResolvedValue(
            { hasModels: false, ready: true, plugins: loaded(false), missingBytes: 7 * 1024 * 1024 } as never);
        stored = { ...stored, aiScoringEnabled: true };
        show('aiAnalysis');

        expect(await screen.findByText('7.0 MB to download')).toBeTruthy();
    });

    it('keeps the download offered when a downloaded model does not load', async () => {
        vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ hasModels: true, ready: true, plugins: loaded(false) } as never);
        stored = { ...stored, aiScoringEnabled: true };
        const { user } = show('aiAnalysis');

        await user.click(await screen.findByRole('button', { name: 'Download models' }));

        expect(await screen.findByText(/could not be loaded/)).toBeTruthy();
        expect(screen.getByRole('button', { name: 'Download models' })).toBeTruthy();
    });

    it('asks before the settings are reset, and Escape answers no', async () => {
        const { user, onClose } = show('diagnostics');
        await user.click(await screen.findByRole('button', { name: 'Reset settings…' }));
        expect(screen.getByRole('alertdialog').textContent).toContain('Your photos are not touched.');

        await user.keyboard('{Escape}');
        expect(onClose).not.toHaveBeenCalled();
        expect(backend.ResetAppConfig).not.toHaveBeenCalled();

        await user.click(screen.getByRole('button', { name: 'Reset settings…' }));
        await user.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Reset' }));
        expect(backend.ResetAppConfig).toHaveBeenCalledOnce();
    });

    it('offers the HEIC decoder on a Mac only, and asks before switching to the slower one', async () => {
        stored.probe = { OS: 'darwin' };
        const { user } = show('diagnostics');
        const box = await screen.findByRole('checkbox', { name: 'Use native macOS HEIC decoder' });

        await user.click(box);
        expect(backend.SetSetting).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', { name: 'Use FFmpeg' }));
        expect(backend.SetSetting).toHaveBeenCalledWith('useNativeSips', 'false');
    });

    it('shows no HEIC decoder elsewhere', async () => {
        show('diagnostics');
        await screen.findByRole('slider', { name: 'Thumbnail workers' });
        expect(screen.queryByRole('checkbox', { name: 'Use native macOS HEIC decoder' })).toBeNull();
    });

    it('explains the AI settings that have no effect while AI analysis is off', async () => {
        const { user } = show('aiAnalysis');
        await screen.findByRole('checkbox', { name: 'Turn on AI analysis' });
        expect(screen.queryByRole('checkbox', { name: 'Keep the description model loaded' })).toBeNull();

        await user.click(screen.getByRole('checkbox', { name: 'Turn on AI analysis' }));

        expect(await screen.findByRole('checkbox', { name: 'Keep the description model loaded' })).toBeTruthy();
    });

    it.each([
        ['Clear AI data', 'Clear', 'ClearAllVLMData'],
        ['Delete model', 'Delete', 'DeleteVLMModel'],
    ] as const)('asks before "%s"', async (button, confirm, call) => {
        const { user } = show('aiAnalysis');
        await user.click(await screen.findByRole('button', { name: button }));
        expect(backend[call]).not.toHaveBeenCalled();
        await user.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: confirm }));
        expect(backend[call]).toHaveBeenCalledOnce();
    });

    it.each([
        ['/tmp/record.csv', 'Saved to /tmp/record.csv'],
        ['', null],
    ])('saves the record of AI use to "%s"', async (path, said) => {
        vi.mocked(backend.ExportAIRecord).mockResolvedValue(path);
        const { user } = show('aiUse');

        const button = await screen.findByRole('button', { name: 'Save the record of AI use…' });
        await user.click(button);

        expect(backend.ExportAIRecord).toHaveBeenCalledOnce();
        if (said) expect((await screen.findByText(said)).getAttribute('role')).toBe('status');
        else expect(screen.queryByText(/^Saved to/)).toBeNull();
    });

    it('says why the record was not saved', async () => {
        vi.mocked(backend.ExportAIRecord).mockRejectedValue('Give the file a name that ends in .csv');
        const { user } = show('aiUse');

        await user.click(await screen.findByRole('button', { name: 'Save the record of AI use…' }));

        expect((await screen.findByRole('alert')).textContent).toContain('ends in .csv');
    });

    it('clears the record only after asking', async () => {
        const { user } = show('aiUse');

        await user.click(await screen.findByRole('button', { name: 'Clear the record…' }));
        const dialog = await screen.findByRole('alertdialog', { name: 'Clear the record of AI use?' });
        expect(backend.ClearAIRecord).not.toHaveBeenCalled();
        await user.click(within(dialog).getByRole('button', { name: 'Clear' }));

        expect(backend.ClearAIRecord).toHaveBeenCalledOnce();
        expect((await screen.findByText('The record is cleared')).getAttribute('role')).toBe('status');
    });

    it('says why the record was not cleared', async () => {
        vi.mocked(backend.ClearAIRecord).mockRejectedValue('The database is busy');
        const { user } = show('aiUse');

        await user.click(await screen.findByRole('button', { name: 'Clear the record…' }));
        await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Clear' }));

        expect((await screen.findByRole('alert')).textContent).toContain('could not be cleared');
    });

    it('says what clearing costs when a provider made descriptions', async () => {
        vi.mocked(backend.GetAIStorageInfo).mockResolvedValue({ paidDescriptions: 12 } as never);
        const { user } = show('aiAnalysis');

        await user.click(await screen.findByRole('button', { name: 'Clear AI data' }));

        expect(screen.getByRole('alertdialog').textContent).toContain(
            '12 descriptions came from an AI provider, and making them again costs money. What you spent stays counted.');
    });

    it('saves the custom instructions when the view is closed in the middle of typing', async () => {
        stored.aiScoringEnabled = true;
        vi.mocked(backend.SetVLMCustomInstructions).mockImplementation(async text => text);
        const { user } = show('aiAnalysis');
        await user.type(await screen.findByRole('textbox', { name: 'Your instructions' }), 'No blur');

        cleanup();

        expect(backend.SetVLMCustomInstructions).toHaveBeenCalledWith('No blur');
    });

    it('changes the size of the photos in the grid', async () => {
        const { user, onCellSize } = show('appearance');
        (await screen.findByRole('slider', { name: 'Photo size' })).focus();
        await user.keyboard('{ArrowRight}');
        expect(onCellSize).toHaveBeenCalledOnce();
        expect(backend.SetSetting).not.toHaveBeenCalled();
    });

    it('offers the themes and reports the choice at once', async () => {
        const { user, onThemeChange } = show('appearance');
        await user.click(await screen.findByRole('combobox', { name: 'Theme' }));
        await user.click(await screen.findByRole('option', { name: 'Follow system' }));
        expect(onThemeChange).toHaveBeenCalledWith('system');
        expect(backend.SetSetting).not.toHaveBeenCalled();
    });
});

describe('SettingsView imported photos', () => {
    it('opens the folder of a device or all of them and offers no way to delete', async () => {
        const { user } = show('import');
        const [all, device] = await screen.findAllByRole('button', { name: 'Show in folder' });
        await user.click(all);
        await user.click(device);
        expect(vi.mocked(backend.OpenFolderInFinder).mock.calls).toEqual([
            ['/pictures/CullSnap Imports'],
            ['/pictures/CullSnap Imports/device-serial-1'],
        ]);
        expect(screen.queryByRole('button', { name: /Clear|Delete|Use default/ })).toBeNull();
        expect(screen.queryByText(/syncs to/)).toBeNull();
    });

    it('changes the folder at once and goes back to the default', async () => {
        vi.mocked(backend.ChooseImportsFolder).mockResolvedValue(status({ dir: '/drive/photos', isDefault: false }));
        vi.mocked(backend.UseDefaultImportsFolder).mockResolvedValue(status());
        const { user } = show('import');
        await screen.findByText('/pictures/CullSnap Imports');

        await user.click(screen.getByRole('button', { name: 'Change…' }));
        expect(await screen.findByText('/drive/photos')).toBeTruthy();
        await user.click(screen.getByRole('button', { name: 'Use default' }));
        expect(await screen.findByText('/pictures/CullSnap Imports')).toBeTruthy();
    });

    it('shows the sync note and the problem, without a button for a folder that is missing', async () => {
        vi.mocked(backend.GetImportsStatus).mockResolvedValue(status({
            exists: false, syncProvider: 'OneDrive', problem: 'The folder is not available.', deviceStats: {}, devicePaths: {}, totalBytes: 0,
        }));
        show('import');
        expect(await screen.findByText('This folder syncs to OneDrive')).toBeTruthy();
        expect(screen.getByRole('alert').textContent).toBe('The folder is not available.');
        expect(screen.queryByRole('button', { name: 'Show in folder' })).toBeNull();
    });

    it('warns about earlier imports in the cache and opens their folder', async () => {
        vi.mocked(backend.GetImportsStatus).mockResolvedValue(status({
            deviceStats: {}, devicePaths: {}, totalBytes: 0, earlierDirs: ['/cache/thumbs/imports'],
        }));
        const { user } = show('import');
        expect(await screen.findByText(/can delete them, so keep a copy elsewhere/)).toBeTruthy();
        expect(screen.queryByText('No imported photos yet')).toBeNull();
        await user.click(screen.getByRole('button', { name: 'Show earlier imports' }));
        expect(backend.OpenFolderInFinder).toHaveBeenLastCalledWith('/cache/thumbs/imports');
    });

    it('shows why a folder was refused', async () => {
        vi.mocked(backend.ChooseImportsFolder).mockRejectedValue('That folder cannot be used');
        const { user } = show('import');
        await user.click(await screen.findByRole('button', { name: 'Change…' }));
        expect((await screen.findByRole('alert')).textContent).toBe('That folder cannot be used');
    });
});

describe('the AI overview', () => {
    it('says for each page how it stands, and opens it', async () => {
        stored.aiScoringEnabled = true;
        vi.mocked(backend.GetAIProviders).mockResolvedValue({
            active: 'a', profiles: [], providers: [{id: 'a', name: 'OpenAI', host: 'api.openai.com', consented: true, keyState: 'set', model: 'm', tested: true, spentUSD: 0, spentTokens: 0, limitUSD: 0, limitTokens: 0}],
        } as never);
        const { user } = show('ai');

        expect(await screen.findByRole('button', {name: /AI analysis.*on · small copies go to OpenAI/})).toBeTruthy();
        expect(screen.getByRole('button', {name: /Use and cost.*nothing this month|Use and cost.*0 tokens/})).toBeTruthy();

        await user.click(screen.getByRole('button', {name: /^AI providers.*OpenAI/}));

        expect(await screen.findByRole('button', {name: 'Add a provider…'})).toBeTruthy();
        // The line that was used is gone, so focus is on the page it led to.
        expect(document.activeElement).toBe(screen.getByRole('button', {name: 'AI providers'}));
    });

    it('names a program on this computer as staying here', async () => {
        stored.aiScoringEnabled = true;
        vi.mocked(backend.GetAIProviders).mockResolvedValue({
            active: 'a', profiles: [], providers: [{id: 'a', name: 'Ollama', host: 'localhost:11434'}],
        } as never);
        show('ai');

        expect(await screen.findByRole('button', {name: /stays on this computer, with the program at localhost:11434/})).toBeTruthy();
    });
});
