import {act, cleanup, render, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {emit, reset} from '../hooks/fakeRuntime';
import {StatusLine} from '../shell/StatusLine';
import {toast} from '../ui/Toast/toast';
import {WaitingForYou} from './WaitingForYou';
import {resetProgramRequests} from './requestsStore';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => import('../hooks/fakeRuntime'));

const NOW = new Date('2027-01-02T12:00:00Z');

const request = (id: string, extra: Record<string, unknown> = {}) => ({
    turn: 0, id, state: 'open', kind: 'rejects', folder: '/shoots/wedding', title: 'Script asks to move 3 rejected photos aside.',
    reason: 'they are blurred', from: 'Script', made: '2027-01-02T11:55:00Z', ends: '2027-01-03T11:55:00Z', ...extra,
});

const waiting = (...list: object[]) => vi.mocked(backend.GetAgentRequests).mockResolvedValue(list as never);

beforeEach(() => {
    vi.useFakeTimers({shouldAdvanceTime: true, now: NOW});
    vi.mocked(backend.GetJobs).mockResolvedValue([]);
    vi.mocked(backend.DeclineAgentRequest).mockResolvedValue(undefined as never);
});
afterEach(() => {
    cleanup();
    reset();
    resetProgramRequests();
    vi.useRealTimers();
    vi.clearAllMocks();
});

describe('WaitingForYou', () => {
    it('says who asks for what, in which folder and for how long', async () => {
        waiting(request('r1'));
        render(<WaitingForYou onReview={() => {}}/>);
        const part = await screen.findByRole('region', {name: 'Waiting for you'});
        expect(within(part).getByText('Script asks to move 3 rejected photos aside.')).toBeTruthy();
        expect(within(part).getByText('wedding · 5 minutes ago · waits 24 more hours')).toBeTruthy();
        expect(within(part).getByText('Script’s reason: they are blurred')).toBeTruthy();
        expect(document.activeElement).toBe(document.body);
    });

    it('shows nothing while nothing waits, or connecting is off', async () => {
        vi.mocked(backend.GetAgentRequests).mockRejectedValue(new Error('off'));
        const {container} = render(<WaitingForYou onReview={() => {}}/>);
        await act(async () => {});
        expect(container.textContent).toBe('');
    });

    it('leaves the requests of an assistant to its conversation', async () => {
        waiting(request('r1', {from: undefined}));
        const {container} = render(<WaitingForYou onReview={() => {}}/>);
        await act(async () => {});
        expect(container.textContent).toBe('');
    });

    it('opens the dialog or declines, as the person chooses', async () => {
        const user = userEvent.setup({advanceTimers: vi.advanceTimersByTime});
        const review = vi.fn();
        const shown = vi.spyOn(toast, 'show');
        waiting(request('r1'), request('r2', {kind: 'open', files: ['/shoots/party'], title: 'Script asks to open the folder “party”.'}));
        render(<WaitingForYou onReview={review}/>);
        await user.click(await screen.findByRole('button', {name: 'Review…'}));
        expect(review).toHaveBeenCalledWith(expect.objectContaining({id: 'r1'}));
        // The whole path of a folder to open is on the card.
        expect(screen.getByText(/^\/shoots\/party · /)).toBeTruthy();
        await user.click(screen.getByRole('button', {name: 'Open folder'}));
        expect(review).toHaveBeenLastCalledWith(expect.objectContaining({id: 'r2'}));
        await user.click(screen.getAllByRole('button', {name: 'Decline'})[0]);
        expect(backend.DeclineAgentRequest).toHaveBeenCalledWith('r1');
        await act(async () => {});
        expect(shown).toHaveBeenCalledWith(expect.objectContaining({title: 'Declined. Script can ask again in an hour.'}));
    });

    it('follows what the backend says waits, and the status line counts it', async () => {
        const open = vi.fn();
        const user = userEvent.setup({advanceTimers: vi.advanceTimersByTime});
        waiting();
        render(<><StatusLine onOpenActivity={open}>counts</StatusLine><WaitingForYou onReview={() => {}}/></>);
        await act(async () => {});
        expect(screen.queryByRole('button', {name: /waiting for you/})).toBeNull();
        waiting(request('r1'), request('r2'));
        await act(async () => emit('requests:changed'));
        await user.click(screen.getByRole('button', {name: '2 waiting for you'}));
        expect(open).toHaveBeenCalled();
        waiting();
        await act(async () => emit('requests:changed'));
        expect(screen.queryByRole('region')).toBeNull();
    });

    it('drops a card that ran out without being told', async () => {
        waiting(request('r1'));
        render(<WaitingForYou onReview={() => {}}/>);
        await screen.findByRole('region');
        waiting();
        await act(async () => vi.advanceTimersByTimeAsync(60_000));
        expect(screen.queryByRole('region')).toBeNull();
    });
});
