import {useEffect, useRef, useState, type ReactNode} from 'react';
import {GetAgentConsent} from '../../../wailsjs/go/app/App';
import {assistantSendsTo} from '../../aiWords';
import type {AgentConsent} from '../../backend';
import {reportError} from '../../errorLog';
import {messageOf} from '../../settings/useSettings';
import {Button} from '../../ui/Button/Button';
import {Dialog} from '../../ui/Dialog/Dialog';
import cloud from '../../cloudai/cloudai.module.css';
import styles from './setup.module.css';
import {CUSTOM, locked, NOT_SENT, onWindows, SEES, STORED_KEYS, unchecked, unlockedOnLinux, WRITTEN} from './words';

export interface SetupSheetProps {
    /** An assistant's id, or that of a program found or chosen and not added yet. */
    id: string;
    /** The open photo, shown as the sample. '' for none. */
    photoPath: string;
    /** Step 2 of 2, after the install. */
    secondStep?: boolean;
    /** The install still runs: the yes waits for it. */
    installing?: boolean;
    /** Why the yes can't be given, such as a failed install. */
    blocked?: string;
    /** A field the yes needs, such as the program's arguments. */
    children?: ReactNode;
    /** Records the yes, with the version of the text that was shown. */
    onAdd: (version: number) => Promise<void>;
    onCancel: () => void;
}

const isWindows = () => navigator.userAgent.includes('Windows');
const isLinux = () => navigator.userAgent.includes('Linux');

async function load(id: string, photoPath: string): Promise<AgentConsent> {
    try {
        return await GetAgentConsent(id, photoPath);
    } catch (e) {
        if (!photoPath) throw e;
        // The open photo can't be the sample. The text stands without one.
        reportError('assistant: consent sample', e);
        return GetAgentConsent(id, '');
    }
}

/** What is asked before an assistant sees anything. Cancel has the focus. */
export function SetupSheet({id, photoPath, secondStep = false, installing = false, blocked, children, onAdd, onCancel}: SetupSheetProps) {
    const cancel = useRef<HTMLButtonElement>(null);
    const [consent, setConsent] = useState<AgentConsent | null>(null);
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);

    useEffect(() => {
        let gone = false;
        load(id, photoPath)
            .then(found => { if (!gone) setConsent(found); })
            .catch(e => { if (!gone) setProblem(messageOf(e)); });
        return () => { gone = true; };
    }, [id, photoPath]);

    const add = async () => {
        if (!consent) return;
        setBusy(true);
        setProblem(null);
        try {
            await onAdd(consent.version);
        } catch (e) {
            setProblem(messageOf(e));
            setBusy(false);
        }
    };

    const name = consent?.name ?? '';
    const company = consent?.sendsTo || name;
    const closeUps = consent?.sees.includes('faces') ?? false;
    const sample = consent?.sample;
    return (
        <Dialog guide="providers" size="medium" onClose={onCancel} initialFocus={cancel}
            title={consent ? `Let ${name} see your photos?` : 'Add an assistant'}
            footer={<>
                <Button ref={cancel} className={cloud.cancel} onClick={onCancel}>Cancel</Button>
                <Button kind="primary" busy={busy} disabled={!consent || installing || !!blocked} onClick={() => void add()}>
                    {name ? `Add ${name}` : 'Add'}
                </Button>
            </>}>
            {/* The text is longer than the window and holds nothing to focus: without this the keyboard can't scroll it. */}
            {/* eslint-disable-next-line jsx-a11y-x/no-noninteractive-tabindex */}
            <div className={cloud.sheet} tabIndex={0} role="group" aria-label="What to know before you add it">
                {secondStep && <p className={styles.steps}>Step 2 of 2: photos</p>}
                {consent && <>
                    <p>{assistantSendsTo(name, consent.sendsTo, closeUps)}.</p>
                    <p><strong>What it sees:</strong></p>
                    <ul>
                        {consent.sees.map(line => <li key={line}>{SEES[line] ?? line}</li>)}
                        <li>{WRITTEN}</li>
                    </ul>
                    <p><strong>Not sent by CullSnap:</strong> {NOT_SENT}</p>
                    {/* Beside the line above, which is only about CullSnap: the program sends things of its own. */}
                    {consent.stillSends && <p>{consent.stillSends}</p>}
                    {sample && (
                        <figure className={cloud.sample}>
                            <img src={sample.src} width={sample.width} height={sample.height} alt={`The copy that ${company} would get`} />
                            <figcaption>
                                A photo as {company} would get it: {sample.width} × {sample.height}, {Math.max(1, Math.round(sample.bytes / 1024))} KB.
                            </figcaption>
                        </figure>
                    )}
                    <p><strong>What it can do:</strong> suggest marks, and offer to show you photos. Nothing is marked until you say so.</p>
                    <p><strong>What to know:</strong></p>
                    <p>
                        {name} is a separate program{consent.publisher ? ` by ${consent.publisher}` : ''}. What it does with your
                        photos is between you and {consent.sendsTo || 'the service it uses'}, and it may keep copies on this computer.
                        {' '}CullSnap can’t limit what it costs.
                    </p>
                    {/* The warning must not hang on a text that a custom one has none of. */}
                    {consent.custom ? <p>{CUSTOM}</p> : consent.canStill && <p>{consent.canStill}</p>}
                    {!consent.custom && isWindows() && <p>{onWindows(name)}</p>}
                    {consent.locked && <p>{locked(name)}</p>}
                    {!consent.custom && !consent.locked && isLinux() && <p>{unlockedOnLinux(name)}</p>}
                    {consent.unchecked && <p>{unchecked(name)}</p>}
                    {consent.storedKeys && <p>{STORED_KEYS}</p>}
                    <p>If these are a client’s photos, check that you may share them.</p>
                    <p className={cloud.hint}>You can remove {name} in Settings under AI at any time.</p>
                </>}
                {children}
                {installing && <p role="status">Installing {name}…</p>}
                {(blocked || problem) && <div role="alert" className={cloud.failed}>{blocked || problem}</div>}
            </div>
        </Dialog>
    );
}
