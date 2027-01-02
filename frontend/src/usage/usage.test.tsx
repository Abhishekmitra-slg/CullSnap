import {act, cleanup, render, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {AIUsage, type AIBudget, type AIUsageLine} from '../backend';
import {emit, reset} from '../hooks/fakeRuntime';
import {resetJobs} from '../jobsStore';
import {toast} from '../ui/Toast/toast';
import {crossed, summarize, summaryText} from './summary';
import {TokenUse} from './TokenUse';
import {UsageStatus} from './UsageStatus';
import {HOLD_MS, resetUsage} from './usageStore';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

const line = (changes: Partial<AIUsageLine> = {}) => ({
    kind: 'key', sourceID: 'openai-1', source: 'OpenAI', model: 'gpt-6-luna', requests: 12, photos: 10,
    inputTokens: 2_000_000, outputTokens: 100_000, totalTokens: 2_100_000, costUSD: 0.42, costKnown: true, free: false, ...changes,
});
const local = line({
    kind: 'local', sourceID: '', source: 'CullSnap’s model', model: 'gemma-4-e4b-it',
    inputTokens: 0, outputTokens: 0, totalTokens: 310_000, costUSD: 0,
});
const budget = (changes: Partial<AIBudget> = {}) => ({
    sourceID: 'openai-1', source: 'OpenAI', spentUSD: 0.42, limitUSD: 5, spentTokens: 2_100_000, limitTokens: 0, ...changes,
});
const usage = (changes: object = {}) => AIUsage.createFrom({
    month: '2026-12', months: ['2026-12', '2026-11'], lines: [line()], budgets: [budget()], runs: [], ...changes,
});

beforeEach(() => {
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    vi.mocked(backend.GetAIUsage).mockResolvedValue(usage());
});
afterEach(() => {
    cleanup();
    resetUsage();
    resetJobs();
    reset();
    vi.useRealTimers();
    vi.restoreAllMocks();
});

describe('what the status line says', () => {
    const studio = line({sourceID: 'custom-1', source: 'LM Studio', totalTokens: 13_000, costUSD: 0, free: true});
    const other = line({sourceID: 'gemini-1', source: 'Gemini', totalTokens: 900_000, costUSD: 1});
    it.each([
        ['one provider with a budget', {}, '2.1M tokens · $0.42 of $5.00', false],
        ['no monthly budget', {budgets: []}, '2.1M tokens · $0.42', false],
        ['an unknown price', {lines: [line({costKnown: false})]}, '2.1M tokens', false],
        ['two providers, one budget', {lines: [line(), other]}, '3.0M tokens · $1.42', false],
        ['never adds this computer to a provider', {lines: [line(), local]}, '2.1M tokens · $0.42 of $5.00', false],
        ['80% of a budget', {budgets: [budget({spentUSD: 4})]}, '2.1M tokens · $0.42 of $5.00', true],
        ['80% of a token budget', {budgets: [budget({limitUSD: 0, limitTokens: 2_500_000})]}, '2.1M tokens · $0.42', true],
        ['a budget used up', {budgets: [budget({spentUSD: 5})]}, 'Budget used up', true],
        ['only this computer', {lines: [local], budgets: []}, '310k tokens · on this computer', false],
        ['nothing yet', {lines: []}, '0 tokens', false],
        ['only a program of one’s own', {lines: [studio], budgets: []}, '13k tokens · no cost', false],
        ['a program of one’s own and this computer', {lines: [studio, local], budgets: []}, '323k tokens · no cost', false],
        ['a program of one’s own beside a provider', {lines: [line(), studio]}, '2.1M tokens · $0.42 of $5.00', false],
    ])('%s', (_name, changes, text, warn) => {
        const summary = summarize(usage(changes), true);
        expect(summary && [summaryText(summary), summary.warn]).toEqual([text, warn]);
    });

    it('says nothing while AI is off and unused, or nothing is known yet', () => {
        expect(summarize(usage({lines: []}), false)).toBeNull();
        expect(summarize(null, true)).toBeNull();
    });

    it('warns only when a line is crossed', () => {
        const at = (spentUSD: number) => usage({budgets: [budget({spentUSD})]});
        expect(crossed(at(3), at(4.1))).toEqual([{source: 'OpenAI', usedUp: false}]);
        expect(crossed(at(4.1), at(4.2))).toEqual([]);
        expect(crossed(at(4.2), at(5))).toEqual([{source: 'OpenAI', usedUp: true}]);
        expect(crossed(at(5), at(5))).toEqual([]);
    });
});

describe('the item in the status line', () => {
    const item = () => screen.findByRole('button', {name: /^AI this month/});

    it('does not call a run that cost nothing a paid one', async () => {
        const free = line({source: 'LM Studio', totalTokens: 26_000, costUSD: 0, free: true});
        vi.mocked(backend.GetAIUsage).mockResolvedValue(usage({lines: [free], budgets: [], lastRun: free}));
        render(<UsageStatus aiEnabled onOpenSettings={vi.fn()} />);
        const user = userEvent.setup();

        await user.click(await item());

        expect((await screen.findByRole('dialog')).textContent).toContain('Last run: 26k tokens · no cost');
    });

    it('opens the details and leads to Settings', async () => {
        const onSettings = vi.fn();
        vi.mocked(backend.GetAIUsage).mockResolvedValue(usage({lines: [line(), local], lastRun: line({totalTokens: 5000, costUSD: 0.01})}));
        render(<UsageStatus aiEnabled onOpenSettings={onSettings} />);
        const user = userEvent.setup();

        await user.click(await item());
        const panel = await screen.findByRole('dialog');
        expect(panel.textContent).toContain('OpenAIgpt-6-luna2.1M tokens · $0.42');
        expect(panel.textContent).toContain('CullSnap’s modelgemma-4-e4b-it310k tokens · no cost');
        expect(panel.textContent).toContain('OpenAI budget: $0.42 of $5.00');
        expect(panel.textContent).toContain('Last paid run: 5k tokens · $0.01');

        await user.click(within(panel).getByRole('button', {name: 'All use and budgets'}));
        expect(onSettings).toHaveBeenCalled();
    });

    it('stops the run that is going on', async () => {
        vi.mocked(backend.GetAIUsage).mockResolvedValue(usage({running: line()}));
        vi.mocked(backend.GetJobs).mockResolvedValue([{id: 7, kind: 'analysis', ended: 0, destination: 'OpenAI'}] as never);
        render(<UsageStatus aiEnabled onOpenSettings={() => {}} />);
        const user = userEvent.setup();

        await user.click(await item());
        await user.click(await screen.findByRole('button', {name: 'Stop'}));

        expect(backend.StopJob).toHaveBeenCalledWith(7);
    });

    it('changes at most every two seconds during a run, and says once that a budget runs out', async () => {
        const said = vi.spyOn(toast, 'show').mockReturnValue('');
        vi.useFakeTimers();
        render(<UsageStatus aiEnabled onOpenSettings={() => {}} />);
        await act(() => vi.advanceTimersByTimeAsync(0));

        const running = (spentUSD: number) => usage({
            running: line(), lines: [line({costUSD: spentUSD})], budgets: [budget({spentUSD})],
        });
        act(() => emit('ai:usage', running(4.1)));
        expect(screen.getByRole('button').textContent).toContain('$0.42');
        expect(said).toHaveBeenCalledTimes(1);

        await act(() => vi.advanceTimersByTimeAsync(HOLD_MS));
        expect(screen.getByRole('button').textContent).toContain('$4.10 of $5.00');
        expect(said).toHaveBeenCalledTimes(1);
    });
});

describe('the token use in Settings', () => {
    it('lists the sources and runs of a month that can be chosen', async () => {
        vi.mocked(backend.GetAIUsage).mockResolvedValue(usage({lines: [line(), local], runs: [{...line(), ended: 1_798_000_000}]}));
        render(<TokenUse />);

        const table = await screen.findByRole('table', {name: 'By source'});
        const rows = within(table).getAllByRole('row').map(row => row.textContent);
        expect(rows[1]).toBe('OpenAI · gpt-6-luna12102,000,000100,0002,100,000$0.42');
        // The local engine tells only a total.
        expect(rows[2]).toBe('CullSnap’s model · gemma-4-e4b-it—10——310,000no cost');
        const runs = screen.getByRole('table', {name: 'Runs of providers'});
        expect(within(runs).getByRole('columnheader', {name: 'Source'})).toBeTruthy();
        expect(within(runs).getByRole('cell', {name: 'OpenAI · gpt-6-luna'})).toBeTruthy();
        // The list takes its name from the label a render after it appears.
        expect((await screen.findByRole('combobox', {name: 'Month'})).textContent).toContain('December 2026');
    });
});
