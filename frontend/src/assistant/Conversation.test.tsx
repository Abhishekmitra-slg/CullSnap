import {Profiler} from 'react';
import {act, cleanup, fireEvent, render, screen, within} from '@testing-library/react';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import {
    addPrompt, clearConversation, HOLD_MS, MAX_ITEMS, MAX_TEXT, receiveCost, receiveLimit, receiveProposal, receiveRequest,
    receiveState, receiveStep, receiveText, receiveUsage, resetAssistant, setDirect, useConversation, useSessionState,
} from './assistantStore';
import {Conversation, type ConversationActions} from './Conversation';

const opened = vi.fn();
vi.mock('../../wailsjs/runtime/runtime', () => ({BrowserOpenURL: (address: string) => opened(address), EventsOn: () => () => {}}));

const actions = (): Required<ConversationActions> => ({
    onSend: vi.fn(), onStop: vi.fn(), onContinue: vi.fn(), onSignIn: vi.fn(), onTryAgain: vi.fn(), onStartNew: vi.fn(),
    onLeave: vi.fn(), onReview: vi.fn(), onApplyAll: vi.fn(), onDismiss: vi.fn(), onUndo: vi.fn(), onShow: vi.fn(),
    onOpen: vi.fn(), onShowFiles: vi.fn(), onDecline: vi.fn(), onChangeLimit: vi.fn(), onDirect: vi.fn(), onTakeBack: vi.fn(),
});
const show = (a = actions()) => {
    const view = render(<Conversation name="Claude" folder="Harbour" where="Small copies go to Anthropic" actions={a} />);
    return {...view, actions: a};
};
const later = () => act(() => { vi.advanceTimersByTime(HOLD_MS); });
const button = (name: string) => screen.getByRole('button', {name});

beforeEach(() => {
    vi.useFakeTimers();
    resetAssistant();
    opened.mockClear();
});
afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

describe('Conversation', () => {
    it('offers examples at first and sends the one clicked', () => {
        const {actions: a} = show();
        fireEvent.click(button('Which of these is sharpest?'));
        expect(a.onSend).toHaveBeenCalledWith('Which of these is sharpest?');
    });

    it('offers to mark by itself only in a conversation, and off', () => {
        const {actions: a} = show();
        expect(screen.queryByRole('checkbox')).toBeNull();
        act(() => {
            clearConversation({agent: 'claude', folder: '/p'});
            receiveState({state: 'ready'});
        });
        const box = screen.getByRole('checkbox', {name: 'Let Claude mark photos that have no mark'});
        expect(box).toHaveProperty('checked', false);
        fireEvent.click(box);
        expect(a.onDirect).toHaveBeenCalledWith(true);
        act(() => setDirect(true));
        expect(box).toHaveProperty('checked', true);
        act(() => clearConversation({agent: 'claude', folder: '/p'}));
        expect(screen.getByRole('checkbox')).toHaveProperty('checked', false);
    });

    it('says what the assistant marked itself and takes it back', () => {
        const {actions: a} = show();
        const proposal = {turn: 1, run: 7, picks: 0, rejects: 0, ratings: 0, yours: 0, changed: 0};
        act(() => receiveProposal({...proposal, state: 'marked', marked: 2}));
        expect(screen.getByText('Claude marked 2 photos itself.')).toBeTruthy();
        expect(screen.queryByRole('button', {name: 'Review'})).toBeNull();
        fireEvent.click(button('Show them'));
        expect(a.onShow).toHaveBeenCalledWith(7);
        fireEvent.click(button('Undo these marks'));
        expect(a.onTakeBack).toHaveBeenCalledWith(7);
        act(() => receiveProposal({...proposal, state: 'taken_back'}));
        expect(screen.getByText('The marks Claude set were taken back.')).toBeTruthy();
        expect(screen.queryByRole('button', {name: 'Undo these marks'})).toBeNull();
    });

    it('sends with Enter, breaks a line with Shift+Enter and leaves with Escape', () => {
        const {actions: a} = show();
        const field = screen.getByRole('textbox', {name: 'Ask Claude'});
        fireEvent.change(field, {target: {value: '  hello  '}});
        fireEvent.keyDown(field, {key: 'Enter', shiftKey: true});
        fireEvent.keyDown(field, {key: 'Enter', isComposing: true});
        fireEvent.keyDown(field, {key: 'Enter', keyCode: 229});
        expect(a.onSend).not.toHaveBeenCalled();
        fireEvent.keyDown(field, {key: 'Enter', metaKey: true});
        expect(a.onSend).toHaveBeenCalledWith('hello', []);
        expect(field).toHaveProperty('value', '');
        fireEvent.keyDown(field, {key: 'Escape'});
        expect(a.onLeave).toHaveBeenCalled();
    });

    it('does not send while the assistant works, and offers Stop', () => {
        act(() => receiveState({state: 'working'}));
        const {actions: a} = show();
        const field = screen.getByRole('textbox');
        fireEvent.change(field, {target: {value: 'more'}});
        fireEvent.keyDown(field, {key: 'Enter'});
        expect(a.onSend).not.toHaveBeenCalled();
        expect(field).toHaveProperty('value', 'more');
        fireEvent.click(screen.getAllByRole('button', {name: 'Stop'})[1]);
        expect(a.onStop).toHaveBeenCalled();
    });

    it('says what it is doing, then folds the steps into one line', () => {
        show();
        act(() => receiveState({state: 'working'}));
        expect(screen.getByText('Waiting for Claude…')).toBeTruthy();
        act(() => receiveStep({turn: 1, id: 'a', action: 'look', photos: 4, done: false}));
        expect(screen.getByText('Looking at 4 photos…')).toBeTruthy();
        act(() => {
            receiveStep({turn: 1, id: 'a', action: 'look', photos: 4, done: true});
            receiveStep({turn: 1, id: 'b', action: 'look', photos: 34, done: true});
            receiveStep({turn: 1, id: 'c', action: 'other', photos: 0, done: true});
            receiveUsage({calls: 3, maxCalls: 200, pictures: 38, maxPictures: 300});
        });
        expect(screen.getByText('Looked at 38 photos · Worked on a step')).toBeTruthy();
        expect(screen.getByText('3 of 200 steps · 38 of 300 pictures')).toBeTruthy();
    });

    it('draws hostile text as text, and opens only an https link that was clicked', () => {
        const {container} = show();
        act(() => receiveText({turn: 1, text: '<script>alert(1)</script> <img src=x> \u202Egnp.exe [pay](https://evil.example/a)'}));
        later();
        expect(container.querySelector('script, img, a')).toBeNull();
        expect(screen.getByRole('group', {name: 'Conversation'}).textContent).toContain('<script>alert(1)</script> <img src=x> gnp.exe pay (');
        expect(opened).not.toHaveBeenCalled();
        fireEvent.click(button('https://evil.example/a'));
        expect(opened).toHaveBeenCalledWith('https://evil.example/a');
    });

    it('reads out whole paragraphs only', () => {
        show();
        act(() => {
            receiveState({state: 'working'});
            receiveText({turn: 1, text: 'One.\n\nTwo is not fin'});
        });
        later();
        const log = screen.getByRole('log', {name: 'Claude says'});
        expect(log.textContent).toBe('One.');
        act(() => {
            receiveText({turn: 1, text: 'ished.'});
            receiveState({state: 'ready'});
        });
        expect(log.textContent).toBe('One.Two is not finished.');
    });

    it('shows a proposal through its life', () => {
        const {actions: a} = show();
        const proposal = {turn: 1, run: 7, picks: 24, rejects: 1, ratings: 0, yours: 2, changed: 1, state: 'open' as const};
        act(() => receiveProposal(proposal));
        expect(screen.getByText('Claude suggests 24 picks, 1 reject.')).toBeTruthy();
        expect(screen.getByText('1 photo you have marked since is left as it is.')).toBeTruthy();
        expect(screen.getByText('2 more are for photos you had marked before. They are applied only if you accept them in the review.')).toBeTruthy();
        expect(document.activeElement).toBe(document.body);
        fireEvent.click(button('Review'));
        fireEvent.click(button('Apply all'));
        fireEvent.click(button('Dismiss'));
        expect([a.onReview, a.onApplyAll, a.onDismiss].map(f => vi.mocked(f).mock.calls[0][0])).toEqual([7, 7, 7]);
        const review = button('Review');
        act(() => receiveProposal({...proposal, state: 'applied', applied: 22}));
        // A new button, so that a key still held does not press Undo.
        expect(review.isConnected).toBe(false);
        expect(screen.getAllByRole('region', {name: 'Suggestions'})).toHaveLength(1);
        expect(screen.getByText('Applied 22')).toBeTruthy();
        fireEvent.click(button('Undo'));
        fireEvent.click(button('Show them'));
        expect(a.onUndo).toHaveBeenCalledWith(7);
        expect(a.onShow).toHaveBeenCalledWith(7);
    });

    it('keeps the requests of a turn in one block, with the reason apart', () => {
        const {actions: a} = show();
        act(() => {
            receiveRequest({kind: 'rejects', folder: '/p', turn: 1, id: 'x', title: 'Claude asks to move 43 rejected photos aside.', reason: 'Blurred\u202E.', state: 'open'});
            receiveRequest({kind: 'rejects', folder: '/p', turn: 1, id: 'y', title: 'Claude asks to export 2 picks.', state: 'open'});
        });
        const block = screen.getByRole('region', {name: 'Requests of Claude'});
        expect(within(block).getByText('Claude’s reason: Blurred.')).toBeTruthy();
        fireEvent.click(within(block).getAllByRole('button', {name: 'Review…'})[1]);
        expect(a.onOpen).toHaveBeenCalledWith(expect.objectContaining({id: 'y'}));
        act(() => receiveRequest({kind: 'rejects', folder: '/p', turn: 1, id: 'y', title: 'Claude asks to export 2 picks.', state: 'closed', outcome: 'Declined'}));
        expect(within(block).getAllByRole('button', {name: 'Review…'})).toHaveLength(1);
        expect(within(block).getByText('Declined')).toBeTruthy();
    });

    it('offers to continue after a limit, to sign in, and to start again', () => {
        const {actions: a} = show();
        act(() => {
            receiveLimit({turn: 1, what: 'calls', more: 200});
            receiveState({state: 'signin'});
        });
        fireEvent.click(button('Continue with 200 more steps'));
        fireEvent.click(button('Sign in'));
        fireEvent.click(button('Try again'));
        act(() => receiveState({state: 'ended', reason: 'Claude stopped answering.'}));
        expect(screen.getByText('Claude stopped answering.')).toBeTruthy();
        expect(screen.queryByText('Its suggestions so far are kept.')).toBeNull();
        act(() => receiveProposal({turn: 1, run: 1, picks: 1, rejects: 0, ratings: 0, yours: 1, changed: 0, state: 'open'}));
        expect(screen.getByText('Its suggestions so far are kept.')).toBeTruthy();
        fireEvent.click(button('Start a new one'));
        for (const called of [a.onContinue, a.onSignIn, a.onTryAgain, a.onStartNew]) expect(called).toHaveBeenCalled();
    });
});

describe('the store', () => {
    it('takes 10,000 pieces of text without drawing what does not follow it', () => {
        let conversations = 0;
        let others = 0;
        function Status() {
            const state = useSessionState();
            return <p>{state}</p>;
        }
        function Follower() {
            const {items} = useConversation();
            return <p>{items.length}</p>;
        }
        render(<>
            <Profiler id="other" onRender={() => others++}><Status /></Profiler>
            <Profiler id="follower" onRender={() => conversations++}><Follower /></Profiler>
        </>);
        act(() => addPrompt('go'));
        for (let i = 0; i < 10_000; i++) receiveText({turn: 1, text: 'word '});
        later();
        expect(others).toBe(1);
        expect(conversations).toBeLessThanOrEqual(3);
    });

    it('bounds what a flood can take', () => {
        show();
        act(() => {
            receiveText({turn: 1, text: 'a'.repeat(MAX_TEXT - 1)});
            receiveText({turn: 1, text: 'bbbb'});
            receiveText({turn: 1, text: 'c'});
        });
        later();
        expect(screen.getByRole('group', {name: 'Conversation'}).textContent).toHaveLength(MAX_TEXT);
        act(() => {
            for (let i = 0; i <= MAX_ITEMS; i++) addPrompt(`p${i}`);
        });
        expect(screen.getByText('Older messages are no longer shown.')).toBeTruthy();
        expect(screen.queryByText('p0')).toBeNull();
    });
});

describe('what a conversation has cost', () => {
    it('stands above the text field with a way to the limit', () => {
        const {actions: a} = show();
        expect(screen.queryByText(/This conversation:/)).toBeNull();
        act(() => receiveCost({spent: 12, limit: 50}));
        expect(screen.getByText(/This conversation: \$0\.12 of \$0\.50/)).not.toBeNull();
        expect(screen.queryByLabelText('Near the limit.')).toBeNull();
        fireEvent.click(button('Change the limit'));
        expect(a.onChangeLimit).toHaveBeenCalled();
    });

    it('warns from four fifths of the limit', () => {
        show();
        act(() => receiveCost({spent: 40, limit: 50}));
        expect(screen.getByLabelText('Near the limit.')).not.toBeNull();
    });
});

describe('at the limit of money', () => {
    it('sends nothing and says what to do', () => {
        const {actions: a} = show();
        act(() => receiveLimit({turn: 1, what: 'budget', more: 50, limit: 50}));
        const field = screen.getByRole('textbox') as HTMLTextAreaElement;
        expect(field.placeholder).toBe('Raise the limit to send');
        fireEvent.change(field, {target: {value: 'And now?'}});
        fireEvent.keyDown(field, {key: 'Enter'});
        expect(a.onSend).not.toHaveBeenCalled();
        expect(field.value).toBe('And now?');
    });

    it('opens the field again once the limit was raised, also if that is stopped at once', () => {
        show();
        act(() => receiveLimit({turn: 1, what: 'budget', more: 50, limit: 50}));
        act(() => receiveState({state: 'working'}));
        act(() => receiveState({state: 'ready'}));
        expect((screen.getByRole('textbox') as HTMLTextAreaElement).placeholder).toBe('Ask Claude');
    });
});
