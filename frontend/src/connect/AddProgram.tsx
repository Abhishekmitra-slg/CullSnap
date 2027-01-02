import {useEffect, useRef, useState} from 'react';
import {AddConnection, GetConnectionConsent} from '../../wailsjs/go/app/App';
import type {ConnectedProgram, ProgramConsent} from '../backend';
import {messageOf} from '../settings/useSettings';
import settings from '../settings/settings.module.css';
import {Button} from '../ui/Button/Button';
import {Dialog} from '../ui/Dialog/Dialog';
import {Select} from '../ui/Select/Select';
import styles from './connect.module.css';
import {defaultName, PROGRAMS, type ProgramKind} from './words';

/** Chooses and names a program, and asks for the agreement. Cancel has the focus. */
export function AddProgram({onAdded, onClose}: {onAdded: (program: ConnectedProgram) => void; onClose: () => void}) {
    const cancel = useRef<HTMLButtonElement>(null);
    const [kind, setKind] = useState<ProgramKind>('claude-code');
    // Empty means the name of the chosen program, so that it follows the choice.
    const [typed, setTyped] = useState('');
    const [consent, setConsent] = useState<ProgramConsent | null>(null);
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);

    useEffect(() => {
        GetConnectionConsent().then(setConsent).catch(e => setProblem(messageOf(e)));
    }, []);

    const name = typed.trim() || defaultName(kind);

    const add = async () => {
        if (!consent) return;
        setBusy(true);
        setProblem(null);
        try {
            onAdded(await AddConnection(name, kind, consent.version));
        } catch (e) {
            setProblem(messageOf(e));
            setBusy(false);
        }
    };

    return (
        <Dialog title="Add a program" guide="providers" onClose={onClose} initialFocus={cancel}
            footer={<>
                <Button ref={cancel} onClick={onClose}>Cancel</Button>
                <Button kind="primary" busy={busy} disabled={!consent} onClick={() => void add()}>Add {name}</Button>
            </>}>
            <div className={settings.block}>
                <Select label="Program" options={[...PROGRAMS]} value={kind} onChange={setKind} />
                <label className={styles.field}>
                    <span>Name</span>
                    <input type="text" value={typed} placeholder={defaultName(kind)} maxLength={60} onChange={e => setTyped(e.target.value)} />
                </label>
                {consent && <>
                    <p className={styles.notes}><strong>What it can see, in the folder that CullSnap shows:</strong></p>
                    <ul className={styles.list}>{consent.sees.map(line => <li key={line}>{line}</li>)}</ul>
                    {consent.notes.map(line => <p key={line} className={styles.notes}>{line}</p>)}
                </>}
                <p className={styles.notes}><strong>What it can do:</strong> look at your photos, suggest marks and start the analysis on this computer. Everything else asks you first.</p>
                <p className={settings.muted}>You can change what it may do, and remove it, at any time.</p>
                {problem && <div role="alert" className={settings.failed}>{problem}</div>}
            </div>
        </Dialog>
    );
}
