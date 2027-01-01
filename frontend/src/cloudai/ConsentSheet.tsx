import {useRef, useState, type ReactNode} from 'react';
import type {AIConsentRequest} from '../backend';
import {messageOf} from '../settings/useSettings';
import {PromptDialog} from './PromptDialog';
import {Button} from '../ui/Button/Button';
import {Dialog} from '../ui/Dialog/Dialog';
import {ExternalLink} from './ExternalLink';
import styles from './cloudai.module.css';

export interface ConsentSheetProps {
    /** Who gets the photos, such as "OpenAI". */
    recipient: string;
    /** Such as "api.openai.com". */
    destination: string;
    /** Such as "To describe and rank photos". */
    purpose: string;
    sent: string[];
    notSent: string[];
    sample: {src: string; width: number; height: number; bytes: number} | null;
    notes: string[];
    /** The recipient's own terms. */
    termsPage?: string;
    /** What holds after agreeing. */
    footnotes?: string[];
    /** A control under the notes, such as the one that shows the prompt. */
    more?: ReactNode;
    agreeLabel: string;
    onAgree: () => Promise<void>;
    onCancel: () => void;
    /** Only shows what is sent, with Close in place of the question. */
    readOnly?: boolean;
}

/** What is asked before anything is sent. Cancel has the focus. */
export function ConsentSheet({recipient, destination, purpose, sent, notSent, sample, notes, termsPage, footnotes = [], more, agreeLabel, onAgree, onCancel, readOnly = false}: ConsentSheetProps) {
    const cancel = useRef<HTMLButtonElement>(null);
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);
    const agree = async () => {
        setBusy(true);
        setProblem(null);
        try {
            await onAgree();
        } catch (e) {
            setProblem(messageOf(e));
            setBusy(false);
        }
    };
    return (
        <Dialog guide="providers" title={readOnly ? `What is sent to ${recipient}` : `Send photos to ${recipient}?`} onClose={onCancel} initialFocus={cancel}
            footer={readOnly ? <Button ref={cancel} onClick={onCancel}>Close</Button> : <>
                <Button ref={cancel} className={styles.cancel} onClick={onCancel}>Cancel</Button>
                <Button kind="primary" busy={busy} onClick={() => void agree()}>{agreeLabel}</Button>
            </>}>
            <div className={styles.sheet}>
                {sent.length > 0 && <>
                    <p>{purpose}, CullSnap sends to <strong>{destination}</strong>:</p>
                    <ul>{sent.map(line => <li key={line}>{line}</li>)}</ul>
                </>}
                {sample && (
                    <figure className={styles.sample}>
                        <img src={sample.src} width={sample.width} height={sample.height} alt={`The copy that ${recipient} would get`} />
                        <figcaption>
                            This is what {recipient} would get: {sample.width} × {sample.height}, {Math.max(1, Math.round(sample.bytes / 1024))} KB.
                        </figcaption>
                    </figure>
                )}
                {notSent.length > 0 && <p><strong>Not sent:</strong> {notSent.join(', ')}.</p>}
                {notes.map(note => <p key={note}>{note}</p>)}
                {more && <div>{more}</div>}
                {termsPage && <p>{recipient}’s own terms decide how long it keeps the photos and what it uses them for. <ExternalLink href={termsPage}>Read them</ExternalLink></p>}
                {!readOnly && footnotes.map(note => <p key={note} className={styles.hint}>{note}</p>)}
                {problem && <div role="alert" className={styles.failed}>{problem}</div>}
            </div>
        </Dialog>
    );
}

// The words for the keys that GetAIConsent answers with.
const SENT: Record<string, string> = {
    picture: 'a small copy of each photo you confirm, at most 1024 pixels wide or high',
    measurements: 'the number of faces and the sharpness that CullSnap measured',
    earlierScores: 'earlier AI scores, when it compares photos of a person',
    instructions: 'your instructions, if you wrote any',
};
const NOT_SENT: Record<string, string> = {
    original: 'the original file',
    names: 'file and folder names',
    dateAndPlace: 'date, place',
    camera: 'camera data',
    people: 'people’s names',
};
const NOTES: Record<string, string> = {
    geminiFree: 'With a free Gemini key, Google uses what you send to improve its products. With a paid account it says it does not.',
    ollamaCloud: 'Ollama also offers cloud models that run on ollama.com. CullSnap refuses them.',
    lmLink: 'With LM Link switched on, LM Studio can run a request on another of your devices.',
    forwards: 'OpenRouter passes the photos on to the company that runs the model. CullSnap asks it to use only companies that don’t collect the data.',
};

const onThisComputer = (host: string) => /^(localhost|127(\.\d+){3}|\[::1\])(:\d+)?$/i.test(host);

/** The consent sheet of one provider, from what the backend says about it. */
export function ProviderConsent({request, onAgree, onCancel, readOnly}: {request: AIConsentRequest; onAgree: () => Promise<void>; onCancel: () => void; readOnly?: boolean}) {
    const {name, host, local, sample} = request;
    const [prompt, setPrompt] = useState(false);
    const words = (keys: string[], table: Record<string, string>) => keys.map(key => table[key] ?? key);
    const where = onThisComputer(host) ? 'on this computer' : 'in your network';
    return (<>
        <ConsentSheet
            more={<Button size="small" onClick={() => setPrompt(true)}>Show the text that is sent</Button>}
            recipient={name}
            destination={host}
            purpose="To describe and rank photos"
            sent={local ? [] : words(request.sent, SENT)}
            notSent={local ? [] : words(request.notSent, NOT_SENT)}
            sample={sample ?? null}
            notes={local
                ? [`The photos go to the program at ${host} ${where}.`, ...words(request.notes ?? [], NOTES)]
                : [
                    'People in the photos can be recognised in the copy.',
                    ...words(request.notes ?? [], NOTES),
                    'If these are a client’s photos, check that you may share them.',
                ]}
            termsPage={local ? undefined : request.privacyPage || undefined}
            footnotes={[
                'CullSnap asks again before each run and shows the expected cost.',
                'You can withdraw this in Settings under AI at any time.',
            ]}
            agreeLabel={`Agree to send photos to ${name}`}
            onAgree={onAgree}
            onCancel={onCancel}
            readOnly={readOnly}
        />
        {prompt && <PromptDialog onClose={() => setPrompt(false)} />}
    </>);
}
