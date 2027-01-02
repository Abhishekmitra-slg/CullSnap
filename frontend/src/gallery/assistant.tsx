// The assistant's conversation on a page of its own, at the width of the
// inspector, until the app has the tab. It is fed as the backend's events would.
import {assistantSendsTo, OWN_ASSISTANT_NAME, ownAssistantSendsTo} from '../aiWords';
import {StrictMode} from 'react';
import {createRoot} from 'react-dom/client';
import '@fontsource-variable/inter/wght.css';
import '../index.css';
import {
    addPrompt, receiveCost, receiveLimit, receiveProposal, receiveRequest, receiveState, receiveStep, receiveText, receiveUsage,
} from '../assistant/assistantStore';
import {Conversation, type ConversationActions} from '../assistant/Conversation';
import {leftToSpend} from '../assistant/sentences';

const nothing = () => {};
const actions: ConversationActions = {
    onSend: nothing, onStop: nothing, onContinue: nothing, onSignIn: nothing, onTryAgain: nothing, onStartNew: nothing,
    onLeave: nothing, onReview: nothing, onApplyAll: nothing, onDismiss: nothing, onUndo: nothing, onShow: nothing,
    onOpen: nothing, onDecline: nothing,
};

function answer() {
    addPrompt('Suggest picks for this shoot');
    receiveState({state: 'working'});
    receiveUsage({calls: 4, maxCalls: 200, pictures: 38, maxPictures: 300});
    receiveStep({turn: 1, id: 'a', action: 'look', photos: 38, done: true});
    receiveText({turn: 1, text: [
        '## Harbour, Saturday',
        '',
        'The **sharpest** frames are in the *second* half. Two things stood out:',
        '',
        '- the boats at dusk, `IMG_0412` above all',
        '- three frames with closed eyes',
        '',
        '| Group | Best | Why |',
        '| --- | --- | --- |',
        '| Boats | 0412 | sharp, level horizon |',
        '| People | 0377 | everybody looks |',
        '',
        'How sharpness is judged: [about focus](https://example.com/focus).',
    ].join('\n')});
}

function cards() {
    answer();
    receiveProposal({turn: 1, run: 1, picks: 24, rejects: 61, ratings: 8, yours: 2, changed: 3, state: 'open'});
    receiveRequest({kind: 'rejects', folder: '/p', turn: 1, id: 'r1', title: 'Claude asks to move 43 rejected photos aside.', reason: 'They are all out of focus.', state: 'open'});
    receiveRequest({kind: 'rejects', folder: '/p', turn: 1, id: 'r2', title: 'Claude asks to export 24 picks.', state: 'closed', outcome: 'Declined'});
    receiveProposal({turn: 2, run: 2, picks: 60, rejects: 25, ratings: 0, yours: 0, changed: 0, state: 'applied', applied: 85});
    receiveLimit({turn: 1, what: 'pictures', more: 300});
    receiveState({state: 'ended', reason: 'Claude stopped answering.'});
}

// CullSnap's own assistant, whose requests cost money, at its limit.
function own() {
    answer();
    receiveCost({spent: 49, limit: 50});
    receiveLimit({turn: 1, what: 'budget', more: 50, limit: 50});
    receiveState({state: 'ready'});
}

// The same with money left.
function ownReady() {
    answer();
    receiveCost({spent: 30, limit: 50});
    receiveState({state: 'ready'});
}

export function showAssistant(theme: string, scene: string): void {
    document.documentElement.dataset.theme = theme;
    const narrow = scene === 'assistant-narrow';
    if (scene === 'assistant') {
        answer();
        receiveStep({turn: 1, id: 'b', action: 'look', photos: 4, done: false});
    } else if (narrow) {
        // The narrowest the conversation is laid out for, with a table that is wider.
        answer();
        receiveText({turn: 1, text: [
            '', '', '| Photo | Sharpness | Composition | Exposure | Faces | Verdict |', '|---|---|---|---|---|---|',
            '| IMG_0412 | excellent | balanced | correct | none | keeper |',
        ].join('\n')});
        receiveProposal({turn: 1, run: 1, picks: 24, rejects: 61, ratings: 8, yours: 1, changed: 0, state: 'open'});
    } else if (scene === 'assistant-own') {
        own();
    } else if (scene === 'assistant-own-ready') {
        ownReady();
    } else {
        cards();
    }
    const ours = scene.startsWith('assistant-own');
    const name = ours ? OWN_ASSISTANT_NAME : 'Claude';
    createRoot(document.getElementById('root')!).render(
        <StrictMode>
            <main style={{width: narrow ? 280 : 340, height: '100%', borderRight: '1px solid var(--color-line)'}}>
                <h1 style={{position: 'absolute', left: 360, top: 16, fontSize: 'var(--font-15)'}}>Assistant</h1>
                <Conversation name={name} folder="Harbour" actions={{...actions, onChangeLimit: nothing}}
                    hint={scene === 'assistant-own-ready' ? leftToSpend(0.5, {spent: 30, limit: 50}) : undefined}
                    where={ours ? ownAssistantSendsTo('OpenAI') : assistantSendsTo('Claude', 'Anthropic', false)} />
            </main>
        </StrictMode>,
    );
}
