import {cleanup, render, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {AIConsentRequest, AIModel, AIProviderInfo, AIProviders, AITestResult, AppConfig, VLMDetailedStatus} from '../backend';
import {BrowserOpenURL} from '../../wailsjs/runtime/runtime';
import {SettingsView} from '../settings/SettingsView';
import {forgetEstimate, photosFor, rememberEstimate, testCost} from './estimate';
import {day, monthUse, tokens} from './format';
import {NO_KEYCHAIN} from './ProviderSheet';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => ({EventsOn: vi.fn(() => () => {}), BrowserOpenURL: vi.fn()}));

// Made up. Written in two parts so that the secret scan does not take it for a real key.
const KEY = 'sk-' + 'test-0123456789abcd';

type Info = Partial<AIProviderInfo>;
const info = (changes: Info = {}): Info => ({
    id: 'openai-1', profile: 'openai', name: 'OpenAI', host: 'api.openai.com', model: 'gpt-6-luna',
    baseURL: 'https://api.openai.com/v1', plainHTTP: false, auth: 'bearer', keyState: 'set', keyHint: 'abcd',
    tested: true, consented: true, active: false, priceIn: '0.1', priceOut: '0.5', priceSource: 'bundled',
    priceDate: '2026-12-31', limitUSD: 5, limitTokens: 2_000_000, spentUSD: 0.42, spentTokens: 5000, local: false, ...changes,
});

// What the backend holds.
let stored: Info[];
let active: string;
let scoring: boolean;

const model = (id: string, why: string, pictures = 'yes') =>
    AIModel.createFrom({id, name: id, why, pictures, priceIn: '0.1', priceOut: '0.5', priceSource: 'bundled'});

beforeEach(() => {
    stored = [];
    active = 'local';
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    scoring = true;
    vi.mocked(backend.GetAppConfig).mockImplementation(async () => AppConfig.createFrom({aiScoringEnabled: scoring, probe: {OS: 'linux'}}));
    vi.mocked(backend.GetAIProviders).mockImplementation(async () => AIProviders.createFrom({
        profiles: [{id: 'openai', name: 'OpenAI', baseURLFixed: true, needsKey: true, keyPage: 'https://example.com/keys', notes: []}],
        providers: stored.map(p => ({...p, active: p.id === active})),
        active,
    }));
    vi.mocked(backend.SaveAIProvider).mockImplementation(async input => {
        if (!input.id) {
            stored = [info({model: '', keyState: 'missing', keyHint: '', tested: false, consented: false})];
            return 'openai-1';
        }
        stored = stored.map(p => p.id === input.id
            ? {...p, model: input.model, limitUSD: input.limitUSD ?? p.limitUSD, tested: p.tested && p.model === input.model} : p);
        return input.id;
    });
    vi.mocked(backend.SaveAIProviderKey).mockImplementation(async (id, key) => {
        stored = stored.map(p => p.id === id ? {...p, keyState: 'set', keyHint: key.slice(-4)} : p);
    });
    vi.mocked(backend.ListAIModels).mockResolvedValue([model('gpt-6.1-terra', 'stronger'), model('gpt-6-luna', 'cheapest'), model('embed', '', 'no')]);
});

afterEach(() => {
    cleanup();
    forgetEstimate();
});

const onSetUpAI = vi.fn();

function show(photoPath = '', section: 'aiProviders' | 'aiAnalysis' = 'aiProviders') {
    render(<SettingsView initialSection={section} theme="dark" onThemeChange={vi.fn()} cellSize={172} onCellSize={vi.fn()} pairs
        onPairs={vi.fn()} advance={false} onAdvance={vi.fn()} strip={false} onStrip={vi.fn()} canvas="theme" onCanvas={vi.fn()} onOpenAbout={vi.fn()} onOpenWhatsNew={vi.fn()}
        setupAIOpen={false} onSetUpAI={onSetUpAI} onClose={vi.fn()} photoPath={photoPath} />);
    return userEvent.setup();
}

const openSheet = async (user: ReturnType<typeof userEvent.setup>, button: string) => {
    await user.click(await screen.findByRole('button', {name: button}));
    return screen.findByRole('dialog');
};

describe('who describes photos', () => {
    it('lists who can, and what each still lacks', async () => {
        stored = [info(), info({id: 'b', name: 'Other', tested: false}), info({id: 'c', name: 'Third', keyState: 'missing'})];
        const user = show('', 'aiAnalysis');

        const group = await screen.findByRole('radiogroup', {name: 'Describe photos with'});
        expect(within(group).getByRole('radio', {name: /CullSnap’s model/})).toHaveProperty('checked', true);
        expect(within(group).getByRole('radio', {name: /OpenAI.*\$0\.42 of \$5\.00 this month/})).toHaveProperty('disabled', false);
        expect(within(group).getByRole('radio', {name: /Other/})).toHaveProperty('disabled', true);
        expect(screen.getByText('Not tested yet')).toBeTruthy();
        expect(screen.getByText('Key missing')).toBeTruthy();
        expect(screen.getByText(/only if you add one and confirm a run/)).toBeTruthy();

        await user.click(within(group).getByRole('radio', {name: /OpenAI/}));
        expect(backend.UseAIProvider).toHaveBeenCalledWith('openai-1');
    });

    it('opens the providers to change one', async () => {
        stored = [info()];
        const user = show('', 'aiAnalysis');

        await user.click(await screen.findByRole('button', {name: 'Providers and keys'}));

        expect(await screen.findByRole('button', {name: 'Edit OpenAI'})).toBeTruthy();
        expect(screen.getByText(/key ends in abcd/)).toBeTruthy();
    });

    it('asks for AI analysis first', async () => {
        stored = [info()];
        scoring = false;
        show('', 'aiAnalysis');

        expect((await screen.findAllByText('Turn on AI analysis to use this.')).length).toBeGreaterThan(0);
        expect(screen.queryByRole('radiogroup', {name: 'Describe photos with'})).toBeNull();
    });

    it('offers to set up the model of this computer', async () => {
        vi.mocked(backend.GetVLMDetailedStatus).mockResolvedValue(VLMDetailedStatus.createFrom({modelName: '', state: 'not_installed'}));
        const user = show('', 'aiAnalysis');
        const group = await screen.findByRole('radiogroup', {name: 'Describe photos with'});

        await user.click(await within(group).findByRole('button', {name: 'Download a description model'}));

        expect(onSetUpAI).toHaveBeenCalled();
    });
});

describe('the providers', () => {
    it('lets an agreement be withdrawn while AI analysis is off', async () => {
        stored = [info()];
        scoring = false;
        const user = show();

        await user.click(await screen.findByRole('button', {name: 'Withdraw agreement for OpenAI'}));

        expect(backend.WithdrawAIConsent).toHaveBeenCalledWith('openai-1');
        expect(screen.queryByRole('button', {name: 'Add a provider…'})).toBeNull();
        expect(screen.queryByRole('button', {name: 'Edit OpenAI'})).toBeNull();
    });
});

describe('the provider sheet', () => {
    it('adds a provider, saves the key, empties the field and picks the lowest-cost model', async () => {
        const user = show();
        const sheet = await openSheet(user, 'Add a provider…');
        expect(sheet.getAttribute('aria-modal')).toBe('true');
        expect(within(sheet).getByRole('button', {name: 'Test connection'})).toHaveProperty('disabled', true);

        const field = within(sheet).getByLabelText('API key') as HTMLInputElement;
        expect(field.type).toBe('password');
        expect(field.getAttribute('autocomplete')).toBe('off');
        // Nothing to save yet.
        expect(within(sheet).getByRole('button', {name: 'Save key'})).toHaveProperty('disabled', true);
        await user.type(field, KEY);
        await user.click(within(sheet).getByRole('button', {name: 'Save key'}));

        expect(backend.SaveAIProviderKey).toHaveBeenCalledWith('openai-1', KEY, false);
        expect(await within(sheet).findByText(/Key saved, ends in abcd/)).toBeTruthy();
        expect(field.value).toBe('');
        expect(document.body.innerHTML).not.toContain(KEY);
        await waitFor(() => expect(stored[0].model).toBe('gpt-6-luna'));
        expect(await within(sheet).findByText(/\$5\.00 is enough for about 17,000 photos/)).toBeTruthy();
    });

    it('shows the backend’s figure for a model once a run was estimated', async () => {
        stored = [info()];
        rememberEstimate({providerID: 'openai-1', model: 'gpt-6-luna', priced: true, photos: 100, expectedUSD: 0.05});
        const user = show();
        const sheet = await openSheet(user, 'Edit OpenAI');

        expect(await within(sheet).findByText(/\$5\.00 is enough for about 10,000 photos/)).toBeTruthy();
    });

    it('leads on to the permission after a test that worked', async () => {
        stored = [info({consented: false})];
        const user = show();
        const sheet = await openSheet(user, 'Edit OpenAI');

        expect(within(sheet).getByRole('button', {name: 'Continue to agreement'})).toBeTruthy();
    });

    it('offers memory only where there is no keychain', async () => {
        vi.mocked(backend.SaveAIProviderKey).mockRejectedValueOnce(NO_KEYCHAIN);
        const user = show();
        const sheet = await openSheet(user, 'Add a provider…');
        const field = within(sheet).getByLabelText('API key') as HTMLInputElement;
        await user.type(field, KEY);
        await user.click(within(sheet).getByRole('button', {name: 'Save key'}));

        const temporary = await within(sheet).findByRole('button', {name: 'Use until CullSnap closes'});
        expect(field.value).toBe('');
        await user.type(field, KEY);
        await user.click(temporary);

        expect(backend.SaveAIProviderKey).toHaveBeenLastCalledWith('openai-1', KEY, true);
        expect(field.value).toBe('');
    });

    it('takes back a provider that got no key', async () => {
        vi.mocked(backend.SaveAIProviderKey).mockRejectedValue('This is not an API key');
        const user = show();
        const sheet = await openSheet(user, 'Add a provider…');
        await user.type(within(sheet).getByLabelText('API key'), 'x y');
        await user.click(within(sheet).getByRole('button', {name: 'Save key'}));
        await within(sheet).findByText('This is not an API key');

        await user.click(within(sheet).getAllByRole('button', {name: 'Close'})[0]);

        expect(backend.RemoveAIProvider).toHaveBeenCalledWith('openai-1');
    });

    it('brings the address of a program such as Ollama and asks for no name', async () => {
        vi.mocked(backend.GetAIProviders).mockImplementation(async () => AIProviders.createFrom({
            profiles: [{id: 'ollama', name: 'Ollama', baseURL: 'http://localhost:11434/v1', baseURLFixed: false, needsKey: false, notes: []}],
            providers: [], active,
        }));
        const user = show();
        const sheet = await openSheet(user, 'Add a provider…');

        expect(within(sheet).getByDisplayValue('http://localhost:11434/v1')).toBeTruthy();
        expect(within(sheet).queryByLabelText('Name')).toBeNull();
        expect(within(sheet).queryByText('How the key is sent')).toBeNull();
        await user.click(within(sheet).getByRole('button', {name: 'Continue without a key'}));

        expect(backend.SaveAIProvider).toHaveBeenCalledWith(expect.objectContaining({
            profile: 'ollama', name: '', auth: '', baseURL: 'http://localhost:11434/v1', plainHTTP: false,
        }));
    });

    it('has nothing left to save once a program such as Ollama is added', async () => {
        vi.mocked(backend.GetAIProviders).mockImplementation(async () => AIProviders.createFrom({
            profiles: [{id: 'ollama', name: 'Ollama', baseURL: 'http://localhost:11434/v1', baseURLFixed: false, needsKey: false, notes: []}],
            providers: stored, active,
        }));
        vi.mocked(backend.SaveAIProvider).mockImplementation(async () => {
            stored = [info({id: 'ollama-1', profile: 'ollama', name: 'Ollama', baseURL: 'http://localhost:11434/v1'})];
            return 'ollama-1';
        });
        stored = [];
        const user = show();
        const sheet = await openSheet(user, 'Add a provider…');

        await user.click(within(sheet).getByRole('button', {name: 'Continue without a key'}));

        await within(sheet).findByRole('button', {name: 'Test connection'});
        expect(within(sheet).queryByRole('button', {name: 'Save changes'})).toBeNull();
    });

    it('sends a typed price back, but not to another model', async () => {
        stored = [info({priceSource: 'typed'})];
        const user = show();
        const sheet = await openSheet(user, 'Edit OpenAI');

        await user.click(await within(sheet).findByRole('combobox', {name: 'Budget for a month'}));
        await user.click(await screen.findByRole('option', {name: '$10'}));
        expect(vi.mocked(backend.SaveAIProvider).mock.lastCall![0]).toMatchObject({priceIn: '0.1', priceOut: '0.5', limitUSD: 10});

        await user.click(within(sheet).getByRole('combobox', {name: 'Model'}));
        await user.click(await screen.findByRole('option', {name: /gpt-6\.1-terra/}));
        expect(vi.mocked(backend.SaveAIProvider).mock.lastCall![0]).toMatchObject({model: 'gpt-6.1-terra', priceIn: '', priceOut: ''});
    });

    it('clears a price with two empty fields', async () => {
        stored = [info({priceSource: 'typed'})];
        const user = show();
        const sheet = await openSheet(user, 'Edit OpenAI');
        await user.click(await within(sheet).findByRole('button', {name: 'Change'}));
        await user.clear(within(sheet).getByLabelText('Dollars per million tokens in'));
        await user.clear(within(sheet).getByLabelText('Dollars per million tokens out'));
        await user.click(within(sheet).getByRole('button', {name: 'Save price'}));

        expect(vi.mocked(backend.SaveAIProvider).mock.lastCall![0]).toMatchObject({priceIn: '', priceOut: ''});
    });

    it('shows a failed test with a short quote, and a test that works', async () => {
        stored = [info({tested: false})];
        vi.mocked(backend.TestAIProvider)
            .mockResolvedValueOnce(AITestResult.createFrom({works: false, problem: 'OpenAI refused the key', kind: 'key', quote: 'q'.repeat(400)}))
            .mockResolvedValueOnce(AITestResult.createFrom({works: true, seconds: 2.14}));
        const user = show();
        const sheet = await openSheet(user, 'Edit OpenAI');
        const test = within(sheet).getByRole('button', {name: 'Test connection'});

        await user.click(test);
        // At the key, where it is replaced, with a line by the button.
        const alert = await within(sheet).findByRole('alert');
        expect(alert.textContent).toBe('OpenAI refused the key' + 'q'.repeat(300));
        expect(within(sheet).getByRole('region', {name: 'Key'}).contains(alert)).toBe(true);
        expect(within(sheet).getByText('The test failed. See API key above.')).toBeTruthy();
        expect(within(sheet).queryByRole('button', {name: 'Continue to agreement'})).toBeNull();

        await user.click(test);
        expect(await within(sheet).findByText('Works. An answer took 2.1 s.')).toBeTruthy();
    });

    it('cancels a running test when it closes', async () => {
        stored = [info()];
        vi.mocked(backend.TestAIProvider).mockReturnValue(new Promise(() => {}));
        const user = show();
        const sheet = await openSheet(user, 'Edit OpenAI');
        await user.click(within(sheet).getByRole('button', {name: 'Test connection'}));

        await user.keyboard('{Escape}');

        await waitFor(() => expect(backend.CancelAITest).toHaveBeenCalled());
    });
});

describe('the consent sheet', () => {
    const request = (changes: object = {}) => AIConsentRequest.createFrom({
        version: 1, name: 'OpenAI', host: 'api.openai.com', local: false, privacyPage: 'https://openai.com/policies/',
        sent: ['picture', 'instructions'], notSent: ['original', 'names'], notes: ['forwards'],
        sample: {src: 'data:image/jpeg;base64,AA==', width: 1024, height: 683, bytes: 178_176}, ...changes,
    });

    it('shows what is sent, has Cancel focused, and agrees to the host it named', async () => {
        stored = [info({consented: false})];
        vi.mocked(backend.GetAIConsent).mockResolvedValue(request());
        const user = show('/shoot/a.jpg');
        const sheet = await openSheet(user, 'Review: OpenAI');

        expect(backend.GetAIConsent).toHaveBeenCalledWith('openai-1', '/shoot/a.jpg');
        expect(within(sheet).getByRole('img')).toBeTruthy();
        expect(sheet.textContent).toContain('This is what OpenAI would get: 1024 × 683, 174 KB.');
        expect(sheet.textContent).toContain('Not sent: the original file, file and folder names.');
        expect(sheet.textContent).toContain('OpenRouter passes the photos on');
        await waitFor(() => expect(document.activeElement?.textContent).toBe('Cancel'));
        await user.click(within(sheet).getByRole('link', {name: 'Read them'}));
        expect(BrowserOpenURL).toHaveBeenCalledWith('https://openai.com/policies/');

        await user.keyboard('{Escape}');
        expect(backend.AgreeToAIProvider).not.toHaveBeenCalled();

        await user.click(await screen.findByRole('button', {name: 'Review: OpenAI'}));
        await user.click(await screen.findByRole('button', {name: 'Agree to send photos to OpenAI'}));
        expect(backend.AgreeToAIProvider).toHaveBeenCalledWith('openai-1', 1, 'api.openai.com');
    });

    it('is shorter for a program on this computer', async () => {
        stored = [info({consented: false})];
        vi.mocked(backend.GetAIConsent).mockResolvedValue(request({local: true, host: 'localhost:11434', notes: [], sample: undefined}));
        const user = show();
        const sheet = await openSheet(user, 'Review: OpenAI');

        expect(sheet.textContent).toContain('The photos go to the program at localhost:11434 on this computer.');
        expect(sheet.textContent).not.toContain('Not sent');
        expect(within(sheet).queryByRole('img')).toBeNull();
    });
});

describe('figures', () => {
    it('words them', () => {
        expect(tokens(2_100_000)).toBe('2.1M');
        expect(tokens(310_000)).toBe('310k');
        expect(day('2026-12-31')).toBe('31 Dec 2026');
        expect(photosFor(5, 0.00029)).toBe('17,000');
        expect(testCost({priceIn: '0.1', priceOut: '0.5'})).toBe('Costs less than a cent.');
        expect(testCost({priceIn: '4', priceOut: '20'})).toBe('Costs about $0.02.');
        expect(monthUse(AIProviderInfo.createFrom(info({limitUSD: 0})))).toBe('$0.42 this month · no monthly budget');
        expect(monthUse(AIProviderInfo.createFrom(info({priceIn: '', priceOut: ''})))).toBe('5k of 2.0M tokens this month');
    });
});
