import {useEffect, useRef, useState} from 'react';
import {FindAgents, GetAgentAgreement} from '../../../wailsjs/go/app/App';
import {ClipboardSetText} from '../../../wailsjs/runtime/runtime';
import type {AgentAgreement, FoundAgent} from '../../backend';
import {reportError} from '../../errorLog';
import {messageOf} from '../../settings/useSettings';
import {Button} from '../../ui/Button/Button';
import {Dialog} from '../../ui/Dialog/Dialog';
import {ExternalLink} from '../../cloudai/ExternalLink';
import cloud from '../../cloudai/cloudai.module.css';
import styles from './setup.module.css';

export interface InstallDialogProps {
    id: string;
    /** Starts the install, which goes on if the dialog is closed. */
    onInstall: (agreement: AgentAgreement) => void;
    /** "Check again" found the program the person installed. */
    onFound: (found: FoundAgent) => void;
    onClose: () => void;
}

/** The maker's terms before CullSnap installs an assistant, or the command to do it oneself. */
export function InstallDialog({id, onInstall, onFound, onClose}: InstallDialogProps) {
    const cancel = useRef<HTMLButtonElement>(null);
    const [agreement, setAgreement] = useState<AgentAgreement | null>(null);
    const [accepted, setAccepted] = useState(false);
    const [byHand, setByHand] = useState(false);
    const [copied, setCopied] = useState(false);
    const [checked, setChecked] = useState('');
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);

    useEffect(() => {
        let gone = false;
        GetAgentAgreement(id)
            .then(found => { if (!gone) setAgreement(found); })
            .catch(e => { if (!gone) setProblem(messageOf(e)); });
        return () => { gone = true; };
    }, [id]);

    const name = agreement?.name ?? '';
    // Where CullSnap can't install it, only the command is left.
    const own = !!agreement && (agreement.held || !agreement.offered);
    const manual = own || byHand;

    const copy = async () => {
        try {
            if (agreement && await ClipboardSetText(agreement.command)) setCopied(true);
        } catch (e) {
            reportError('assistant: copy', e);
        }
    };
    const check = async () => {
        setBusy(true);
        setChecked('');
        setProblem(null);
        try {
            const found = (await FindAgents()).find(one => one.agent === id);
            if (!found) setChecked('Not found yet. CullSnap looks in the folders of your PATH and of npm.');
            else if (found.tooOld) setChecked(`Found ${found.name} ${found.version}, which is too old. Update it, then check again.`);
            else onFound(found);
        } catch (e) {
            setProblem(messageOf(e));
        }
        setBusy(false);
    };

    const title = !agreement ? 'Add an assistant' : own ? `Add ${name}` : `Install ${name}?`;
    return (
        <Dialog guide="providers" onClose={onClose} initialFocus={cancel} title={title}
            footer={manual ? <>
                {!own && <Button kind="quiet" onClick={() => setByHand(false)}>Back</Button>}
                <Button ref={cancel} className={cloud.cancel} onClick={onClose}>Cancel</Button>
                <Button kind="primary" busy={busy} disabled={!agreement} onClick={() => void check()}>Check again</Button>
            </> : <>
                <Button kind="quiet" className={cloud.apart} onClick={() => setByHand(true)}>Install it myself…</Button>
                <Button ref={cancel} className={cloud.cancel} onClick={onClose}>Cancel</Button>
                <Button kind="primary" disabled={!agreement || !accepted} aria-describedby={accepted ? undefined : 'accept-first'}
                    onClick={() => agreement && onInstall(agreement)}>Install</Button>
            </>}>
            <div className={cloud.sheet}>
                {agreement && !manual && <>
                    <p className={styles.steps}>Step 1 of 2: install</p>
                    <p>
                        {agreement.publisher} · version {agreement.version} · {agreement.downloadMB} MB to download,{' '}
                        {agreement.diskMB} MB on disk
                    </p>
                    <p className={styles.address}>Where: {agreement.folder}</p>
                    <p>{agreement.summary}</p>
                    {/* A long licence has to be scrollable with the keys. */}
                    {/* eslint-disable-next-line jsx-a11y-x/no-noninteractive-tabindex */}
                    <div className={styles.licence} role="region" aria-label={`Licence of ${name}`} tabIndex={0}>
                        {agreement.license}
                    </div>
                    {agreement.links.map(link => (
                        <p key={link.url} className={styles.address}>
                            {link.title}: <ExternalLink href={link.url}>{link.url}</ExternalLink>
                        </p>
                    ))}
                    <label className={cloud.choice}>
                        <input type="checkbox" checked={accepted} onChange={e => setAccepted(e.target.checked)} />
                        <span>I have read and accept {agreement.publisher}’s terms for {name}</span>
                    </label>
                    {!accepted && <p id="accept-first" className={cloud.hint}>Tick the box above to install.</p>}
                </>}
                {agreement && manual && <>
                    {agreement.held && <p>CullSnap can’t install {name} for you yet. Install it with this command, then press Check again.</p>}
                    {agreement.needs && <p>Needs {agreement.needs}. <ExternalLink href="https://nodejs.org/">nodejs.org</ExternalLink></p>}
                    <code className={styles.command}>{agreement.command}</code>
                    <div className={cloud.actions}>
                        <Button size="small" onClick={() => void copy()}>{copied ? 'Copied' : 'Copy'}</Button>
                    </div>
                    <p className={cloud.hint}>
                        CullSnap never runs this. npm also installs other packages that {name} needs, which CullSnap can’t check.
                        If npm says it has no permission, don’t use sudo.{' '}
                        <ExternalLink href="https://docs.npmjs.com/resolving-eacces-permissions-errors-when-installing-packages-globally">npm explains what to do</ExternalLink>
                    </p>
                    <p role="status">{checked}</p>
                </>}
                {problem && <div role="alert" className={cloud.failed}>{problem}</div>}
            </div>
        </Dialog>
    );
}
