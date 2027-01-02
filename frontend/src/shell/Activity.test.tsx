import { act, cleanup, render, renderHook, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { emit, reset } from '../hooks/fakeRuntime';
import { resetJobs } from '../jobsStore';
import { closeRunSheet, useRunSheetRequest } from '../cloudai/runRequest';
import { Activity } from './Activity';
import { StatusLine } from './StatusLine';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

const job = (id: number, kind: string, extra: Record<string, unknown> = {}) => ({
    id, kind, dir: '', done: 0, total: 0, unit: 'photos', step: '', state: 'running',
    message: '', canStop: true, started: Date.now() - 2000, ended: 0, ...extra,
});
const send = (...list: object[]) => act(() => emit('jobs-changed', list));

beforeEach(() => {
    vi.mocked(backend.GetJobs).mockResolvedValue([]);
});
afterEach(() => {
    cleanup();
    reset();
    resetJobs();
    vi.useRealTimers();
});

describe('StatusLine', () => {
    const line = () => render(<StatusLine onOpenActivity={vi.fn()}>8 photos</StatusLine>);

    it('names the most important running job and counts the others', async () => {
        line();
        await act(async () => {});
        send(job(1, 'thumbnails', { done: 3, total: 8 }), job(2, 'analysis', { done: 1, total: 8 }));

        expect(screen.getByRole('button').textContent).toBe('AI analysis 1 of 8 and 1 more');
    });

    it('shows work only once it has run for a second', async () => {
        vi.useFakeTimers();
        line();
        await act(async () => {});
        send(job(1, 'export', { started: Date.now() }));
        expect(screen.queryByRole('button')).toBeNull();

        act(() => { vi.advanceTimersByTime(1000); });

        expect(screen.getByRole('button').textContent).toBe('Export ');
    });

    it('names a failure until Activity has shown it', async () => {
        line();
        await act(async () => {});
        send(job(1, 'export', { state: 'failed', ended: Date.now() }));
        expect(screen.getByRole('button').textContent).toBe('Export failed');

        render(<Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} />);

        expect(screen.queryByRole('button', { name: 'Export failed' })).toBeNull();
    });

    it('names a failure of an older job after a newer one has been seen', async () => {
        line();
        await act(async () => {});
        send(job(1, 'export'), job(2, 'import', { state: 'done', ended: Date.now() }));
        render(<Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} />);
        cleanup();
        line();
        send(job(1, 'export', { state: 'failed', ended: Date.now() }), job(2, 'import', { state: 'done', ended: Date.now() }));

        expect(screen.getByRole('button', { name: 'Export failed' })).toBeTruthy();
    });

    it('says when work ended with a part of it failed', async () => {
        line();
        await act(async () => {});
        send(job(1, 'analysis', { state: 'partial', ended: Date.now() }));

        expect(screen.getByRole('button', { name: 'AI analysis had problems' })).toBeTruthy();
    });

    it('tells a screen reader of starts and ends, not of the numbers', async () => {
        line();
        await act(async () => {});
        const said = () => document.querySelector('[aria-live]')!.textContent;
        send(job(1, 'import'));
        expect(said()).toBe('Import started');
        send(job(1, 'import', { done: 4, total: 8 }));
        expect(said()).toBe('Import started');
        send(job(1, 'import', { state: 'done', ended: Date.now() }));
        expect(said()).toBe('Import finished');
    });
});

describe('Activity', () => {
    it('asks for the list once, and can stop running work', async () => {
        vi.mocked(backend.GetJobs).mockResolvedValue([job(7, 'analysis', { step: 'scoring', done: 2, total: 4 })] as never);
        render(<Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} />);

        await userEvent.click(await screen.findByRole('button', { name: 'Stop AI analysis' }));

        expect(backend.StopJob).toHaveBeenCalledWith(7);
        expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('2');
        expect(screen.getByText('Scoring photos · on this computer · 2 of 4')).toBeTruthy();
    });

    it('pauses an analysis, and continues the last paused run of a folder', async () => {
        render(<Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} />);
        await act(async () => {});
        send(job(7, 'analysis', { dir: '/photos', canPause: true }));
        expect(screen.getByText('Starting')).toBeTruthy();
        await userEvent.click(screen.getByRole('button', { name: 'Pause AI analysis' }));
        expect(backend.PauseJob).toHaveBeenCalledWith(7);

        const paused = job(7, 'analysis', { dir: '/photos', state: 'paused', done: 796, total: 1284, ended: Date.now() });
        send(paused);
        expect(screen.getByRole('progressbar', { name: 'Paused at 796 of 1,284' }).getAttribute('aria-valuenow')).toBe('796');
        vi.mocked(backend.RunAIAnalysis).mockRejectedValueOnce('AI scoring is disabled');
        await userEvent.click(screen.getByRole('button', { name: 'Continue' }));
        expect(backend.RunAIAnalysis).toHaveBeenCalledWith('/photos');
        expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'The analysis could not continue: AI scoring is disabled');

        // Another folder's analysis has to end first.
        send(paused, job(8, 'analysis', { dir: '/other', canPause: true }));
        expect(screen.getByRole('button', { name: 'Continue' })).toHaveProperty('disabled', true);
        expect(screen.getByText('Available when the running analysis ends')).toBeTruthy();

        // Once the folder has a newer run, the old pause has nothing to continue.
        send(paused, job(9, 'analysis', { dir: '/photos', state: 'done', ended: Date.now() }));
        expect(screen.queryByRole('button', { name: 'Continue' })).toBeNull();
    });

    it('works out the time left after five seconds', async () => {
        vi.useFakeTimers();
        render(<Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} />);
        await act(async () => {});
        send(job(1, 'analysis', { total: 100 }));
        act(() => { vi.advanceTimersByTime(4000); });
        send(job(1, 'analysis', { done: 4, total: 100 }));
        expect(screen.queryByText(/left$/)).toBeNull();

        act(() => { vi.advanceTimersByTime(6000); });
        send(job(1, 'analysis', { done: 10, total: 100 }));

        expect(screen.getByText('about 2 min left')).toBeTruthy();
    });

    it('lists what has finished, newest first, with its note and action', async () => {
        const onClick = vi.fn();
        render(<Activity notes={{ duplicates: { detail: '2 groups in Goa', action: { label: 'Review', onClick } } }} onShowPhotos={() => false} onReview={() => {}} />);
        await act(async () => {});
        const ended = { ended: Date.now(), canStop: false };
        send(job(1, 'scan', { state: 'done', ...ended }), job(2, 'duplicates', { state: 'done', ...ended }),
            job(3, 'export', { state: 'partial', message: '1 photo failed', ...ended }));

        const items = within(screen.getByRole('list', { name: 'Finished' })).getAllByRole('listitem');

        expect(items.map(item => item.querySelector('span')!.textContent)).toEqual(['Export', 'Similar shots']);
        expect(items[0].textContent).toContain('1 photo failed');
        // Trouble is marked, success is not.
        expect(items.map(item => item.querySelector('svg') !== null)).toEqual([true, false]);
        await userEvent.click(within(items[1]).getByRole('button', { name: 'Review' }));
        expect(onClick).toHaveBeenCalled();
    });
});

it.each(['done', 'cancelled'])('does not keep thumbnails that ended as %s', async state => {
    render(<Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} />);
    await act(async () => {});

    send(job(1, 'thumbnails', { state, ended: Date.now(), canStop: false }));

    expect(screen.getByText('Nothing is running.')).toBeTruthy();
});

describe('with an AI provider', () => {
    const analysis = (state: string) => job(1, 'analysis', {dir: '/photos', state, ended: Date.now()});
    const listed = async (state: string) => {
        render(<Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} />);
        await act(async () => {});
        send(analysis(state));
        await act(async () => {});
    };
    beforeEach(() => {
        vi.mocked(backend.RunAIAnalysis).mockReset().mockResolvedValue(undefined);
        vi.mocked(backend.ContinueCloudRun).mockReset().mockResolvedValue(undefined);
        vi.mocked(backend.GetAppConfig).mockResolvedValue({aiProvider: 'openai-1'} as never);
        vi.mocked(backend.PausedCloudRun).mockResolvedValue({canContinue: true, priced: true, leftUSD: 0.4012, leftTokens: 0, photos: 5, reason: ''});
    });
    afterEach(() => {
        vi.mocked(backend.GetAppConfig).mockReset();
        act(closeRunSheet);
    });

    it.each(['paused', 'partial'])('continues a %s run under the amount on the button', async state => {
        await listed(state);
        await userEvent.setup().click(screen.getByRole('button', {name: 'Continue · up to $0.41'}));

        expect(backend.ContinueCloudRun).toHaveBeenCalledWith('/photos');
        expect(backend.RunAIAnalysis).not.toHaveBeenCalled();
    });

    it('asks again where the confirmed run can’t go on', async () => {
        vi.mocked(backend.PausedCloudRun).mockResolvedValue({canContinue: false, priced: false, leftUSD: 0, leftTokens: 0, photos: 0, reason: 'x'});
        const {result} = renderHook(useRunSheetRequest);
        await listed('partial');
        await userEvent.setup().click(screen.getByRole('button', {name: 'Continue…'}));

        expect(backend.ContinueCloudRun).not.toHaveBeenCalled();
        expect(backend.RunAIAnalysis).not.toHaveBeenCalled();
        expect(result.current).toEqual({dir: '/photos', scope: 'missing', forgetPeople: false});
    });

    it('opens the sheet when continuing is refused after all', async () => {
        vi.mocked(backend.ContinueCloudRun).mockRejectedValue('A photo of this run was changed');
        const {result} = renderHook(useRunSheetRequest);
        await listed('paused');
        await userEvent.setup().click(screen.getByRole('button', {name: 'Continue · up to $0.41'}));

        expect(result.current?.dir).toBe('/photos');
    });

    it('says where photos are sent, in Activity and in the status line', async () => {
        render(<><Activity notes={{}} onShowPhotos={() => false} onReview={() => {}} /><StatusLine onOpenActivity={vi.fn()}>8 photos</StatusLine></>);
        await act(async () => {});
        send(job(1, 'analysis', {step: 'describe', done: 120, total: 1240, destination: 'OpenAI'}));

        const text = 'Describing photos · sending to OpenAI · 120 of 1,240';
        expect(screen.getByRole('contentinfo').querySelector('button svg')).not.toBeNull();
        expect(within(screen.getByRole('contentinfo')).getByRole('button').textContent).toBe(text);
        // In Activity the count has its own line.
        const running = within(screen.getByRole('list', {name: 'Running'}));
        expect(running.getByText('Describing photos · sending to OpenAI')).toBeTruthy();
        expect(running.getByText('120 of 1,240')).toBeTruthy();
    });
});
