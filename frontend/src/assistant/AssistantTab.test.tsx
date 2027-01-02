import {act, cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import type {AgentInfo, AssistantModels, AssistantSignIn} from '../backend';
import {AssistantTab} from './AssistantTab';
import {receiveCost, receiveProposal, receiveState, resetAssistant} from './assistantStore';
import type {AssistantChoice} from '../settings/useAssistants';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => ({BrowserOpenURL: vi.fn(), EventsOn: () => () => {}}));

const codex = {id: 'codex', name: 'Codex', sendsTo: 'OpenAI', setUp: true} as AgentInfo;

beforeEach(() => {
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    vi.mocked(backend.GetAssistantModels).mockResolvedValue({models: [], current: ''} as unknown as AssistantModels);
});

afterEach(() => {
    cleanup();
    resetAssistant();
});

function tab(folder: string) {
    return <AssistantTab assistants={[codex]} folder={folder} current={`${folder}/a.jpg`} selected={() => [`${folder}/b.jpg`]} onLeave={() => {}} onReviewRequest={() => {}} />;
}

async function ask(user: ReturnType<typeof userEvent.setup>, text: string) {
    await user.type(screen.getByRole('textbox', {name: 'Ask Codex'}), `${text}{Enter}`);
}

describe('AssistantTab', () => {
    it('starts a conversation about the folder with the first question, once', async () => {
        const user = userEvent.setup();
        render(tab('/shoots/harbour'));
        await ask(user, 'Which is sharpest?');
        await ask(user, 'And the second?');
        expect(vi.mocked(backend.StartAssistant).mock.calls).toEqual([['codex', '/shoots/harbour']]);
        expect(backend.AskAssistant).toHaveBeenLastCalledWith({
            text: 'And the second?', current: '/shoots/harbour/a.jpg', selected: ['/shoots/harbour/b.jpg'], mentioned: [],
        });
        expect(screen.getByText('Which is sharpest?')).toBeTruthy();
    });

    it('does not ask about another folder in a conversation of the first', async () => {
        const user = userEvent.setup();
        const view = render(tab('/shoots/harbour'));
        await ask(user, 'Which is sharpest?');
        view.rerender(tab('/shoots/wedding'));
        expect(screen.queryByRole('textbox')).toBeNull();
        await user.click(screen.getByRole('button', {name: 'Start one about wedding'}));
        expect(backend.StartAssistant).toHaveBeenLastCalledWith('codex', '/shoots/wedding');
        expect(screen.queryByText('Which is sharpest?')).toBeNull();
    });

    it('asks the waiting question again once signed in', async () => {
        vi.mocked(backend.AskAssistant).mockResolvedValueOnce({methods: [{id: 'chatgpt', name: '', description: ''}]} as AssistantSignIn);
        const user = userEvent.setup();
        render(tab('/shoots/harbour'));
        await ask(user, 'Which is sharpest?');
        act(() => receiveState({state: 'signin'}));
        await user.click(screen.getByRole('button', {name: 'Sign in'}));
        expect(backend.SignInAgent).toHaveBeenCalledWith('chatgpt');
        expect(backend.AskAssistant).toHaveBeenCalledTimes(2);
    });

    it('says why a question failed, and offers only what is built for suggestions', async () => {
        vi.mocked(backend.AskAssistant).mockRejectedValue('Codex is not there any more');
        const user = userEvent.setup();
        render(tab('/shoots/harbour'));
        await ask(user, 'Which is sharpest?');
        expect((await screen.findByRole('alert')).textContent).toContain('Codex is not there any more');
        act(() => receiveProposal({turn: 1, run: 7, picks: 2, rejects: 0, ratings: 0, yours: 0, changed: 0, state: 'open'}));
        expect(screen.queryByRole('button', {name: 'Apply all'})).toBeNull();
        await user.click(screen.getByRole('button', {name: 'Dismiss'}));
        expect(backend.DismissProposal).toHaveBeenCalledWith(7);
    });
});

it('says on the first send what CullSnap’s assistant may cost', async () => {
    const own = {id: 'own', name: 'CullSnap’s assistant', sendsTo: 'OpenAI', setUp: true, limitUSD: 0.5} as AssistantChoice;
    const user = userEvent.setup();
    render(<AssistantTab assistants={[own]} folder="/shoots/harbour" current="" selected={() => []} onLeave={() => {}} onReviewRequest={() => {}} />);
    await user.type(screen.getByRole('textbox'), 'Which is sharpest?');
    expect(screen.getByText('Up to $0.50 left in this conversation')).toBeTruthy();
    await user.click(screen.getByRole('button', {name: 'Send'}));
    act(() => receiveCost({spent: 30, limit: 50}));
    expect(screen.getByText('Up to $0.20 left in this conversation')).toBeTruthy();
});
