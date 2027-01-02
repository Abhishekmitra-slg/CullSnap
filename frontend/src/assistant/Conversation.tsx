import {TriangleAlert} from 'lucide-react';
import {memo, useLayoutEffect, useRef, type ReactNode} from 'react';
import {Button} from '../ui/Button/Button';
import {useConversation} from './assistantStore';
import {Card, LimitCard, ProposalCard, RequestsCard, ShowCard, type ProposalActions, type RequestActions} from './cards';
import {Composer} from './Composer';
import type {NamedPhoto} from './mentions';
import {Markdown} from './Markdown';
import {visible} from './parseMarkdown';
import {costSoFar, doing, limitsUsed, stepsDone} from './sentences';
import type {Item, ProposalEvent, Snapshot} from './types';
import styles from './assistant.module.css';

export interface ConversationActions extends ProposalActions, RequestActions {
    /** mentioned holds the photos that the text names. */
    onSend: (text: string, mentioned?: string[]) => void;
    onStop: () => void;
    onContinue: () => void;
    /** Missing where the assistant can only be signed in from its own program. */
    onSignIn?: () => void;
    onTryAgain: () => void;
    onStartNew: () => void;
    onLeave: () => void;
    onShowFiles?: (files: readonly string[]) => void;
    /** Opens where the limit of a conversation is set. */
    onChangeLimit?: () => void;
    /** Turns "let it mark photos itself" on or off. Missing hides the switch. */
    onDirect?: (on: boolean) => void;
}

export interface ConversationProps {
    /** The assistant's name, and where the photos go: both come from the catalog
     * and the one sentence for it. */
    name: string;
    where: string;
    folder: string;
    /** The model select, once there is one to choose. */
    model?: ReactNode;
    /** What else has to be said before the next question, such as why it failed. */
    notice?: ReactNode;
    /** Takes the place of the text field where nothing can be asked. */
    instead?: ReactNode;
    /** Suggestions that still wait. Those the conversation has a card for are left out. */
    waiting?: readonly (ProposalEvent & {by: string})[];
    /** What sending may still cost, where it costs money. */
    hint?: string;
    /** The photos of the folder, which "@" lists. */
    photos?: readonly NamedPhoto[];
    /** The run that is being reviewed in the grid. */
    reviewing?: number;
    actions: ConversationActions;
}

const EXAMPLES = ['Which of these is sharpest?', 'Find photos with closed eyes', 'Suggest picks for this shoot'];

// Each entry draws only when it changes, so that a long conversation costs
// nothing while its last answer grows.
const Entry = memo(function Entry({item, name, actions, reviewing}: {item: Item; name: string; actions: ConversationActions; reviewing: boolean}) {
    switch (item.kind) {
        case 'prompt': return <p className={styles.prompt}><span className={styles.hidden}>You: </span>{visible(item.text)}</p>;
        case 'text': return <Markdown text={item.text} />;
        case 'steps': {
            const line = stepsDone(item.steps);
            return line ? <p className={styles.steps}>{line}</p> : null;
        }
        case 'proposal': return <ProposalCard name={name} proposal={item.proposal} actions={actions} reviewing={reviewing} />;
        case 'requests': return <RequestsCard name={name} requests={item.requests} actions={actions} />;
        case 'limit': return <LimitCard name={name} limit={item.limit} onContinue={actions.onContinue} />;
        case 'show': return <ShowCard name={name} files={item.files} onShow={actions.onShowFiles} />;
    }
});

// The paragraphs that are finished, for a screen reader: it hears whole
// paragraphs, not each piece as it arrives.
function finished({items, state}: Snapshot): {at: string; text: string}[] {
    const last = items[items.length - 1];
    if (last?.kind !== 'text') return [];
    const paragraphs = visible(last.text).split(/\n{2,}/);
    if (state === 'working') paragraphs.pop();
    // Each keeps its key, so that only a new one is read.
    return paragraphs.map((text, i) => ({at: `${last.key}.${i}`, text})).filter(p => p.text.trim()).slice(-3);
}

function running(items: readonly Item[]) {
    const last = items[items.length - 1];
    return last?.kind === 'steps' ? [...last.steps].reverse().find(step => !step.done) : undefined;
}

export function Conversation({name, where, folder, model, notice, instead, waiting = [], reviewing, hint, photos, actions}: ConversationProps) {
    const conversation = useConversation();
    const {state, reason, items, usage, cost, clipped, direct, subject} = conversation;
    const busy = state === 'starting' || state === 'working' || state === 'stopping';
    const last = items[items.length - 1];
    const atLimit = !busy && last?.kind === 'limit' && last.limit.what === 'budget' && !last.passed;
    const suggested = items.some(item => item.kind === 'proposal');
    const earlier = waiting.filter(p => !items.some(item => item.kind === 'proposal' && item.proposal.run === p.run));
    const stop = <Button size="small" onClick={actions.onStop} busy={state === 'stopping'}>Stop</Button>;
    const scroller = useRef<HTMLDivElement>(null);
    const atEnd = useRef(true);

    // New text scrolls into view only for somebody who is reading the end.
    useLayoutEffect(() => {
        const el = scroller.current;
        if (el && atEnd.current) el.scrollTop = el.scrollHeight;
    }, [items, state]);

    return (
        <div className={styles.conversation}>
            <header className={styles.head}>
                <div className={styles.title}>
                    <h2>{name}</h2>
                    <span className={styles.note}>{folder}</span>
                    {model}
                    {busy && stop}
                </div>
                <p className={styles.note}>{where}</p>
                {actions.onDirect && subject && (state === 'ready' || state === 'working') && (
                    <div>
                        <label className={styles.direct}>
                            <input type="checkbox" checked={direct} aria-describedby="direct-note"
                                onChange={e => actions.onDirect?.(e.target.checked)} />
                            Let {name} mark photos that have no mark
                        </label>
                        <p id="direct-note" className={styles.note}>Photos you marked are never changed. Off again in a new conversation.</p>
                    </div>
                )}
                {usage && <p className={styles.note}>{limitsUsed(usage)}</p>}
                {cost && (
                    <p className={styles.note}>
                        {/* The sign says with more than colour that the limit is near. */}
                        {cost.spent >= cost.limit * 0.8 && <><TriangleAlert size={12} aria-label="Near the limit." /> </>}
                        {costSoFar(cost)}
                        {actions.onChangeLimit && <> · <button type="button" className={styles.link}
                            aria-label="Change the limit" onClick={actions.onChangeLimit}>Change</button></>}
                    </p>
                )}
            </header>
            {/* It scrolls, so the keyboard must reach it. */}
            {/* eslint-disable-next-line jsx-a11y-x/no-noninteractive-tabindex */}
            <div ref={scroller} className={styles.entries} tabIndex={0} role="group" aria-label="Conversation"
                onScroll={e => {
                    const el = e.currentTarget;
                    atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
                }}>
                {earlier.map(p => <ProposalCard key={p.run} name={p.by} proposal={p} actions={actions} reviewing={p.run === reviewing} />)}
                {items.length === 0 && earlier.length === 0 && state !== 'ended' && !instead && (
                    <div className={styles.examples}>
                        {EXAMPLES.map(example => (
                            <Button key={example} size="small" aria-disabled={busy} onClick={() => !busy && actions.onSend(example)}>{example}</Button>
                        ))}
                    </div>
                )}
                {clipped && <p className={styles.note}>Older messages are no longer shown.</p>}
                {items.map(item => <Entry key={item.key} item={item} name={name} actions={actions}
                    reviewing={item.kind === 'proposal' && item.proposal.run === reviewing} />)}
                {state === 'signin' && (
                    <Card label="Sign in" actions={<>
                        {actions.onSignIn && <Button size="small" kind="primary" onClick={actions.onSignIn}>Sign in</Button>}
                        <Button size="small" onClick={actions.onTryAgain}>Try again</Button>
                    </>}>
                        <p>Sign in to {name} to continue.</p>
                    </Card>
                )}
                {state === 'ended' && (
                    <Card label="Ended" actions={<Button size="small" onClick={actions.onStartNew}>Start a new one</Button>}>
                        <p>This conversation has ended.</p>
                        {reason && <p className={styles.note}>{reason}</p>}
                        {suggested && <p className={styles.note}>Its suggestions so far are kept.</p>}
                    </Card>
                )}
                {notice}
                {/* Stop stands here too: it is where the eye is while one waits. */}
                {busy && (
                    <div className={styles.working}>
                        <p role="status">
                            {state === 'starting' ? `Starting ${name}…` : state === 'stopping' ? 'Stopping…' : doing(name, running(items))}
                        </p>
                        {stop}
                    </div>
                )}
            </div>
            <div className={styles.hidden} role="log" aria-label={`${name} says`}>
                {finished(conversation).map(p => <p key={p.at}>{p.text}</p>)}
            </div>
            {instead ?? <Composer name={name} busy={busy} hint={hint} photos={photos} blocked={atLimit ? 'Raise the limit to send' : undefined} onSend={actions.onSend} onLeave={actions.onLeave} />}
        </div>
    );
}
