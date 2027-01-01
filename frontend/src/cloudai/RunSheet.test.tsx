import {act, cleanup, render, screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {AIConsentRequest, AppConfig, CloudRunEstimate} from '../backend';
import {emit, reset} from '../hooks/fakeRuntime';
import {toast} from '../ui/Toast/toast';
import {endText, RunSheetHost} from './RunSheet';
import {closeRunSheet, requestAnalysis} from './runRequest';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

const estimate = (changes: Partial<CloudRunEstimate> = {}) => CloudRunEstimate.createFrom({
    id: 'ticket-1', providerID: 'openai-1', provider: 'OpenAI', host: 'api.openai.com', model: 'gpt-6-luna',
    photos: 1240, rejected: 35, videos: 2, groups: 90, described: 70, otherModel: 0, otherText: 0,
    missingPhotos: 1240, pickedPhotos: 212, allPhotos: 1310, priced: true, local: false,
    expectedUSD: 0.35, capUSD: 0.72, expectedTokens: 2_100_000, capTokens: 0, limitUSD: 5, monthLeftUSD: 4.58,
    spentUSD: 0.42, limitTokens: 0, monthLeftTokens: 0, spentTokens: 0, enough: 0, problem: '', reason: '', ...changes,
});

const onSettings = vi.fn();

beforeEach(() => {
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    onSettings.mockReset();
    vi.mocked(backend.GetAppConfig).mockResolvedValue(AppConfig.createFrom({aiProvider: 'openai-1'}));
    vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ready: true, hasModels: true} as never);
    vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate());
});
afterEach(() => {
    cleanup();
    act(closeRunSheet);
    reset();
    vi.restoreAllMocks();
});

async function open(scope: 'missing' | 'all' = 'missing', forgetPeople = false) {
    render(<RunSheetHost photoPath="/p/1.jpg" onOpenSettings={onSettings} />);
    await act(() => requestAnalysis('/p', {scope, forgetPeople}));
    const dialog = await screen.findByRole('dialog');
    return {dialog, user: userEvent.setup()};
}

const facts = (dialog: HTMLElement) =>
    [...dialog.querySelectorAll('dt')].map(dt => `${dt.textContent}: ${dt.nextElementSibling?.textContent}`);
const button = (name: string | RegExp) => screen.getByRole('button', {name});

describe('the one way an analysis starts', () => {
    it('starts at once with the engine on this computer', async () => {
        vi.mocked(backend.GetAppConfig).mockResolvedValue(AppConfig.createFrom({aiProvider: 'local'}));
        render(<RunSheetHost photoPath="" onOpenSettings={onSettings} />);
        await act(() => requestAnalysis('/p', {scope: 'all', forgetPeople: true}));

        expect(backend.ClearAIData).toHaveBeenCalledWith('/p', true);
        expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/p');
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('asks first with a provider, and clears nothing', async () => {
        const {dialog} = await open('all');

        expect(within(dialog).getByRole('radio', {name: 'All photos again (1,310)'})).toHaveProperty('checked', true);
        expect(backend.EstimateCloudRun).toHaveBeenCalledWith('/p', 'all', []);
        expect(backend.ClearAIData).not.toHaveBeenCalled();
        expect(backend.RunAIAnalysis).not.toHaveBeenCalled();
        expect(backend.StartCloudRun).not.toHaveBeenCalled();
        // Analyzing again can't be had without descriptions.
        expect(screen.queryByRole('button', {name: /^Skip descriptions/})).toBeNull();
    });
});

describe('the run sheet', () => {
    it('shows what is sent and what it costs, with the focus on Cancel', async () => {
        const {dialog, user} = await open();

        expect(facts(dialog)).toEqual([
            'Sent: small copies of 1,240 photos, to OpenAI (gpt-6-luna)',
            'Cost: about $0.35, at most $0.72 Change',
            'Tokens: about 2.1 million',
            'This month: $4.58 of $5.00 left',
        ]);
        expect(dialog.textContent).toContain('Left out: 35 rejected photos and 2 videos.');
        expect(dialog.textContent).toContain('Includes about 90 requests that compare photos of the same person.');
        await waitFor(() => expect(document.activeElement).toBe(button('Cancel')));

        // Enter by habit cancels.
        await user.keyboard('{Enter}');
        expect(backend.StartCloudRun).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('sends what was estimated, with the typed limit', async () => {
        const {user} = await open('all', true);

        await user.click(button('Change the limit of this run'));
        const field = screen.getByRole('textbox', {name: 'Limit of this run in dollars'});
        await user.clear(field);
        await user.type(field, '9{Enter}');
        expect(backend.StartCloudRun).not.toHaveBeenCalled();
        expect(screen.getByRole('alert').textContent).toBe('This month’s budget has $4.58 left');
        expect(button('Send 1,240 photos')).toHaveProperty('disabled', true);

        await user.clear(field);
        expect(screen.getByRole('alert').textContent).toBe('Enter an amount above 0');
        await user.type(field, '1.50');
        await user.click(button('Send 1,240 photos'));

        expect(backend.StartCloudRun).toHaveBeenCalledWith('ticket-1', {forgetPeople: true, capUSD: 1.5, capTokens: 0});
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    });

    it('keeps the people when the choice moves off all photos', async () => {
        const {user} = await open('all', true);

        await user.click(screen.getByRole('radio', {name: /^Photos without a description/}));
        await user.click(await screen.findByRole('button', {name: 'Send 1,240 photos'}));

        expect(backend.StartCloudRun).toHaveBeenCalledWith('ticket-1', {forgetPeople: false, capUSD: 0, capTokens: 0});
    });

    it('takes a token limit where the price is unknown', async () => {
        vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate({
            priced: false, expectedTokens: 1_900_000, capTokens: 4_200_000, limitUSD: 0, monthLeftUSD: 0, capUSD: 0,
            limitTokens: 10_000_000, monthLeftTokens: 8_000_000,
        }));
        const {dialog, user} = await open();

        expect(facts(dialog).slice(1)).toEqual([
            'Cost: CullSnap doesn’t know this model’s price.',
            'Tokens: about 1.9 million, at most 4.2 million Change',
            'This month: 8.0 million of 10.0 million tokens left',
        ]);
        await user.click(button('Change the limit of this run'));
        await user.clear(screen.getByRole('textbox'));
        await user.type(screen.getByRole('textbox'), '3,000,000');
        await user.click(button('Send 1,240 photos'));

        expect(backend.StartCloudRun).toHaveBeenCalledWith('ticket-1', {forgetPeople: false, capUSD: 0, capTokens: 3_000_000});
    });

    it('says how far a low budget goes', async () => {
        vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate({enough: 400, capUSD: 0.11, monthLeftUSD: 0.11}));
        const {dialog} = await open();

        expect(dialog.textContent).toContain('This month’s budget leaves room for about 400 of 1,240 photos. The other 840 stay without a description.');
        expect(button('Send about 400 photos')).toBeTruthy();
        expect(facts(dialog)[1]).toBe('Cost: about $0.11, at most $0.11 Change');
    });

    it.each([
        ['nothing', {}, 'All photos have a description.'],
        ['budget', {}, 'This month’s budget of $5.00 is used up.'],
        ['key', {problem: 'The API key is missing. Enter it again'}, 'The API key is missing. Enter it again.'],
    ])('sends nothing for %s', async (reason, changes, text) => {
        vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate({id: '', reason, ...changes}));
        const {dialog} = await open();

        await waitFor(() => expect(dialog.textContent).toContain(text));
        expect(button('Send')).toHaveProperty('disabled', true);
    });

    it('leads to Settings', async () => {
        vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate({id: '', reason: 'consent', problem: 'Agree first'}));
        const {user} = await open();
        await user.click(await screen.findByRole('button', {name: 'Open settings'}));

        expect(onSettings).toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('makes a new estimate when this one is too old, and reads out what changed', async () => {
        vi.mocked(backend.StartCloudRun).mockRejectedValueOnce('The estimate is out of date. Look at the new one');
        const {dialog, user} = await open();
        vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate({id: 'ticket-2', photos: 1250, capUSD: 0.73}));

        await user.click(button('Send 1,240 photos'));

        await waitFor(() => expect(dialog.textContent).toContain(
            'Changed: 1,250 photos (was 1,240), at most $0.73 (was $0.72).'));
        expect(document.activeElement).toBe(button('Cancel'));
        expect(backend.StartCloudRun).toHaveBeenCalledTimes(1);
    });

    it('keeps the sheet and says why a limit is refused', async () => {
        vi.mocked(backend.StartCloudRun).mockRejectedValue('The limit of this run must be at least $0.0100');
        const {user} = await open();
        await user.click(button('Send 1,240 photos'));

        expect((await screen.findByRole('alert')).textContent).toContain('at least $0.0100');
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('notes descriptions of another model and of other instructions', async () => {
        vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate({otherModel: 310, otherText: 1}));
        const {dialog} = await open();

        expect(dialog.textContent).toContain('310 were described by another model. Scores of different models don’t compare well.');
        expect(dialog.textContent).toContain('1 was made before you changed your instructions. Choose “All photos again” to renew them.');
    });

    it('counts another scope when it is chosen', async () => {
        const {user} = await open();
        await user.click(screen.getByRole('radio', {name: 'Only picked ones of these (212)'}));

        expect(backend.EstimateCloudRun).toHaveBeenLastCalledWith('/p', 'picked', []);
    });

    it.each([
        [true, 'Only selected ones of these (2)'],
        [false, 'Only shown ones of these (2)'],
    ])('offers the photos at hand (selected: %s)', async (selected, label) => {
        vi.mocked(backend.EstimateCloudRun).mockResolvedValue(estimate({shownPhotos: 2}));
        const narrowed = {paths: ['/p/1.jpg', '/p/2.jpg'], selected};
        render(<RunSheetHost photoPath="" narrowed={narrowed} onOpenSettings={onSettings} />);
        await act(() => requestAnalysis('/p', {scope: 'missing', forgetPeople: false}));
        await userEvent.setup().click(await screen.findByRole('radio', {name: label}));

        expect(backend.EstimateCloudRun).toHaveBeenLastCalledWith('/p', 'shown', narrowed.paths);
    });

    it('scores on this computer only when asked to', async () => {
        const {user} = await open();
        await user.click(await screen.findByRole('button', {name: 'Skip descriptions and score on this computer only'}));

        expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/p');
        expect(backend.StartCloudRun).not.toHaveBeenCalled();
    });

    it('does not offer that without the local models', async () => {
        vi.mocked(backend.GetAIScoringStatus).mockResolvedValue({ready: false, hasModels: false} as never);
        await open();

        expect(screen.queryByRole('button', {name: /^Skip descriptions/})).toBeNull();
    });

    it('shows what is sent, read-only', async () => {
        vi.mocked(backend.GetAIConsent).mockResolvedValue(AIConsentRequest.createFrom({
            version: 1, name: 'OpenAI', host: 'api.openai.com', local: false, sent: ['picture'], notSent: ['names'], notes: [],
        }));
        const {user} = await open();
        await user.click(button('What is sent'));

        const sheet = await screen.findByRole('dialog', {name: 'What is sent to OpenAI'});
        expect(backend.GetAIConsent).toHaveBeenCalledWith('openai-1', '/p/1.jpg');
        expect(within(sheet).queryByRole('button', {name: /Allow/})).toBeNull();
        expect(within(sheet).getAllByRole('button', {name: 'Close'}).length).toBeGreaterThan(0);
    });
});

describe('the end of a paid run', () => {
    const paid = {priced: true, spentUSD: 0.31, spentTokens: 5000, limit: '', left: 0};

    it('says what it used', async () => {
        const show = vi.spyOn(toast, 'show').mockReturnValue('');
        render(<RunSheetHost photoPath="" onOpenSettings={onSettings} />);
        act(() => emit('ai:complete', {described: 12, paid}));

        expect(show).toHaveBeenCalledWith(expect.objectContaining({detail: '12 photos described. $0.31 spent.'}));
        act(() => emit('ai:complete', {described: 3}));
        expect(show).toHaveBeenCalledTimes(1);
    });

    it('says why it stopped', () => {
        expect(endText({...paid, limit: 'run', left: 310}, 90)).toBe('Stopped at the limit of this run. 310 photos are left. $0.31 spent.');
        expect(endText({...paid, limit: 'month', left: 1}, 0)).toBe('This month’s budget is reached. 1 photo is left. $0.31 spent.');
        expect(endText({...paid, priced: false, spentTokens: 12_000}, 1)).toBe('1 photo described. 12,000 tokens used.');
        expect(endText({...paid, spentUSD: 0.001}, 1)).toBe('1 photo described. Less than $0.01 spent.');
    });
});
