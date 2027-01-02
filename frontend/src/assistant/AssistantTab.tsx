// The tab of the inspector: the conversation, joined to the backend. What is
// said and done arrives as events, which assistantStore takes in.
import {useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode} from 'react';
import {
    AskAssistant, CancelAssistantTurn, ContinueAssistant, DeclineAgentRequest, DismissProposal, GetAssistantModels,
    SetAssistantMarksDirectly, SetAssistantModel, SignInAgent, StartAssistant,
} from '../../wailsjs/go/app/App';
import {assistantSendsTo, OWN_ASSISTANT, ownAssistantSendsTo} from '../aiWords';
import type {AssistantModels, AssistantSignIn} from '../backend';
import {reportError} from '../errorLog';
import {baseName} from '../paths';
import type {AssistantChoice} from '../settings/useAssistants';
import {messageOf} from '../settings/useSettings';
import {Button} from '../ui/Button/Button';
import {Select} from '../ui/Select/Select';
import {PhotoChips} from './photoChips';
import {usePhotoChips, type ChipPhoto} from './usePhotoChips';
import {addPrompt, clearConversation, setDirect, useConversation} from './assistantStore';
import {Conversation, type ConversationActions, type ConversationProps} from './Conversation';
import {leftToSpend} from './sentences';
import styles from './assistant.module.css';
import type {RequestEvent} from './types';

export interface AssistantTabProps {
    /** The assistants that have been added, at least one. */
    assistants: readonly AssistantChoice[];
    /** The open folder, '' for none. */
    folder: string;
    /** The photo on screen and the selected ones, named to the assistant with each question. */
    current: string;
    selected: () => string[];
    /** The folder's photos, which "@" lists and ids in answers become chips of. */
    photos?: readonly ChipPhoto[];
    onPickPhoto?: (path: string) => void;
    onLeave: () => void;
    /** Opens the usual dialog for a step that the assistant asks for. */
    onReviewRequest: (request: RequestEvent, askedBy: string) => void;
    /** What the cards can do with suggestions and offered photos. */
    suggestions?: Pick<ConversationActions, 'onReview' | 'onApplyAll' | 'onUndo' | 'onShow' | 'onShowFiles' | 'onDismiss' | 'onTakeBack'>;
    /** Suggestions of this folder that still wait, also from before a restart. */
    waiting?: ConversationProps['waiting'];
    reviewing?: number;
    onChangeLimit?: () => void;
}

const NO_PHOTOS: readonly ChipPhoto[] = [];
const NO_MODELS: AssistantModels['models'] = [];

export function AssistantTab({
    assistants, folder, current, selected, photos = NO_PHOTOS, onPickPhoto, onLeave, onReviewRequest, suggestions, waiting, reviewing, onChangeLimit,
}: AssistantTabProps) {
    const {subject, state, cost, items} = useConversation();
    const chipOf = usePhotoChips(items, photos, onPickPhoto, subject);
    const named = useMemo(() => photos.map(p => ({name: baseName(p.Path), path: p.Path})), [photos]);
    const [chosen, setChosen] = useState('');
    const [problem, setProblem] = useState('');
    const [signIn, setSignIn] = useState<AssistantSignIn | null>(null);
    const [models, setModels] = useState<AssistantModels | null>(null);
    // Asked again after a sign-in: the question that had to wait for it.
    const unasked = useRef<{text: string; mentioned: string[]} | null>(null);

    const id = subject?.agent || chosen;
    const assistant = assistants.find(a => a.id === id) ?? assistants[0];
    const elsewhere = subject !== null && subject.folder !== folder;

    const fail = (what: string, e: unknown) => {
        reportError(`assistant: ${what}`, e);
        setProblem(messageOf(e));
    };

    const loadModels = () => GetAssistantModels().then(setModels).catch(e => reportError('assistant: models', e));

    const start = async (): Promise<boolean> => {
        setProblem('');
        setSignIn(null);
        setModels(null);
        try {
            await StartAssistant(assistant.id, folder);
        } catch (e) {
            fail('start', e);
            return false;
        }
        clearConversation({agent: assistant.id, folder});
        return true;
    };

    const turn = async (what: string, run: () => Promise<AssistantSignIn | null | undefined>) => {
        setProblem('');
        try {
            const needed = await run();
            setSignIn(needed ?? null);
            if (needed) return;
            unasked.current = null;
            await loadModels();
        } catch (e) {
            fail(what, e);
        }
    };

    const ask = (question: {text: string; mentioned: string[]}) => turn('ask', () => {
        unasked.current = question;
        return AskAssistant({...question, current, selected: selected()});
    });

    const send = async (text: string, mentioned: string[] = []) => {
        if (!subject && !await start()) return;
        addPrompt(text);
        await ask({text, mentioned});
    };

    // A conversation stays about its folder. Another folder's photos are not sent
    // to it: a new one is started, by the person.
    useEffect(() => {
        setProblem('');
    }, [folder]);

    const method = signIn?.methods[0];
    const built: ConversationActions = {
        onSend: (text, mentioned) => void send(text, mentioned),
        onStop: () => void CancelAssistantTurn().catch(e => fail('stop', e)),
        onContinue: () => void turn('continue', ContinueAssistant),
        onSignIn: method && (() => {
            setProblem('');
            SignInAgent(method.id).then(() => {
                setSignIn(null);
                if (unasked.current) void ask(unasked.current);
            }).catch(e => fail('sign in', e));
        }),
        onTryAgain: () => {
            if (unasked.current) void ask(unasked.current);
        },
        onStartNew: () => void start(),
        onLeave,
        onDirect: on => void SetAssistantMarksDirectly(on).then(() => setDirect(on)).catch(e => fail('marking directly', e)),
        onDismiss: run => void DismissProposal(run).catch(e => fail('dismiss', e)),
        onOpen: request => onReviewRequest(request, assistant.name),
        onDecline: id => void DeclineAgentRequest(id).catch(e => fail('decline', e)),
        ...suggestions,
        onChangeLimit: assistant.id === OWN_ASSISTANT ? onChangeLimit : undefined,
    };
    // The same functions at every render, so that an entry of the conversation
    // draws again only when it changes itself.
    const latest = useRef(built);
    useLayoutEffect(() => {
        latest.current = built;
    });
    const canSignIn = !!method;
    const canReview = !!suggestions;
    const canChangeLimit = !!built.onChangeLimit;
    const actions = useMemo<ConversationActions>(() => ({
        onSend: (text, mentioned) => latest.current.onSend(text, mentioned),
        onStop: () => latest.current.onStop(),
        onContinue: () => latest.current.onContinue(),
        onSignIn: canSignIn ? () => latest.current.onSignIn?.() : undefined,
        onTryAgain: () => latest.current.onTryAgain(),
        onStartNew: () => latest.current.onStartNew(),
        onLeave: () => latest.current.onLeave(),
        onDirect: on => latest.current.onDirect?.(on),
        onDismiss: run => latest.current.onDismiss?.(run),
        onOpen: request => latest.current.onOpen?.(request),
        onDecline: id => latest.current.onDecline?.(id),
        ...(canReview && {
            onReview: (run: number) => latest.current.onReview?.(run),
            onApplyAll: (run: number) => latest.current.onApplyAll?.(run),
            onUndo: (run: number) => latest.current.onUndo?.(run),
            onShow: (run: number) => latest.current.onShow?.(run),
            onShowFiles: (files: readonly string[]) => latest.current.onShowFiles?.(files),
            onTakeBack: (run: number) => latest.current.onTakeBack?.(run),
        }),
        onChangeLimit: canChangeLimit ? () => latest.current.onChangeLimit?.() : undefined,
    }), [canSignIn, canReview, canChangeLimit]);

    const offered = models?.models ?? NO_MODELS;
    const note = assistant.tooOld
        ? `This version of ${assistant.name} is too old. Update it.`
        : assistant.newerThanTried || assistant.versionUnknown ? `CullSnap has not tried this version of ${assistant.name}.` : '';

    let instead: ReactNode;
    if (!folder) {
        instead = <p className={styles.note}>Open a folder to ask about its photos.</p>;
    } else if (elsewhere) {
        instead = (
            <div className={styles.actions}>
                <p className={styles.note}>This conversation is about {baseName(subject.folder)}.</p>
                <Button size="small" onClick={() => void start()}>Start one about {baseName(folder)}</Button>
            </div>
        );
    }

    return (
        <PhotoChips.Provider value={chipOf}>
        <Conversation
            photos={named}
            name={assistant.name}
            waiting={waiting}
            reviewing={reviewing}
            // The most that sending may still cost, where money is counted.
            hint={assistant.limitUSD ? leftToSpend(assistant.limitUSD, subject ? cost : null) : undefined}
            where={assistant.id === OWN_ASSISTANT
                ? ownAssistantSendsTo(assistant.sendsTo)
                : assistantSendsTo(assistant.name, assistant.sendsTo, false)}
            folder={baseName(subject?.folder ?? folder)}
            actions={actions}
            instead={instead}
            model={<>
                {!subject && assistants.length > 1 && (
                    <Select label="Assistant" value={assistant.id} onChange={setChosen}
                        options={assistants.map(a => ({value: a.id, label: a.name}))} />
                )}
                {subject && offered.length > 1 && models && (
                    <Select label="Model" value={models.current} options={offered.map(m => ({value: m.id, label: m.name}))}
                        onChange={model => void SetAssistantModel(assistant.id, model).then(loadModels).catch(e => fail('model', e))} />
                )}
            </>}
            notice={<>
                {note && <p className={styles.note}>{note}</p>}
                {state === 'signin' && signIn && signIn.methods.length === 0 && (
                    <p className={styles.note}>Sign in with {assistant.name}’s own program, then press Try again.</p>
                )}
                {problem && <p role="alert" className={styles.note}>{problem}</p>}
            </>}
        />
        </PhotoChips.Provider>
    );
}
