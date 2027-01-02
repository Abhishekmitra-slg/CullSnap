import {useEffect, useState} from 'react';
import {GetConnectionEntry} from '../../wailsjs/go/app/App';
import {ClipboardSetText} from '../../wailsjs/runtime/runtime';
import type {ConnectedProgram, ProgramEntry} from '../backend';
import {reportError} from '../errorLog';
import {messageOf} from '../settings/useSettings';
import settings from '../settings/settings.module.css';
import {Button} from '../ui/Button/Button';
import styles from './connect.module.css';
import {programLabel} from './words';

function how(kind: string, program: string): string {
    const name = program === 'script' ? 'your script' : programLabel(program);
    switch (kind) {
    case 'command': return `To connect it, run this once in a terminal. Then start a new session in ${name}.`;
    case 'settings': return `To connect it, add this to the settings of ${name} for connected servers, and start it again.`;
    default: return 'A script runs commands like this one:';
    }
}

/** What to give the program so that it finds CullSnap. It holds no secret. */
export function ProgramSetup({program}: {program: ConnectedProgram}) {
    const [entry, setEntry] = useState<ProgramEntry | null>(null);
    const [copied, setCopied] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);

    useEffect(() => {
        GetConnectionEntry(program.id).then(setEntry).catch(e => {
            reportError('connect: entry', e);
            setProblem(messageOf(e));
        });
    }, [program.id]);

    const copy = () => {
        if (!entry) return;
        ClipboardSetText(entry.text).then(() => setCopied(true)).catch(e => {
            reportError('connect: copy', e);
            setProblem('It could not be copied. Select the text and copy it.');
        });
    };

    return (
        <div className={settings.block}>
            <div className={settings.group}>Connect</div>
            {problem && <div role="alert" className={settings.failed}>{problem}</div>}
            {entry && !entry.text && <p>Install the <code>cullsnap</code> command below to use it from a script.</p>}
            {entry?.text && <>
                <p>{how(entry.kind, program.program)}</p>
                <pre className={styles.copy}>{entry.text}</pre>
                <div className={settings.buttons}><Button onClick={copy}>{copied ? 'Copied' : 'Copy'}</Button></div>
            </>}
        </div>
    );
}
