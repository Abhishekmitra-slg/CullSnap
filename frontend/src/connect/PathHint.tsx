import {useState} from 'react';
import {TriangleAlert} from 'lucide-react';
import {ClipboardSetText} from '../../wailsjs/runtime/runtime';
import {reportError} from '../errorLog';
import settings from '../settings/settings.module.css';
import {Button} from '../ui/Button/Button';
import styles from './connect.module.css';

/** What to do when a terminal would not find the command by its name. */
export function PathHint({path}: {path: string}) {
    const [copied, setCopied] = useState(false);
    // Windows takes the folder up from the person's settings when a terminal starts.
    const folder = path.slice(0, path.lastIndexOf('/')).replaceAll("'", `'\\''`);
    const line = path.startsWith('/') ? `export PATH='${folder}':"$PATH"` : '';
    const copy = () => {
        ClipboardSetText(line).then(() => setCopied(true)).catch(e => reportError('connect: copy', e));
    };
    return (
        <div className={settings.block}>
            <p className={`${settings.warning} ${styles.folder}`}>
                <TriangleAlert size={14} aria-hidden="true" />
                {line ? 'Your terminal does not look there yet. Add this line to its start-up file, such as .zshrc or .bashrc:'
                    : 'Your terminal does not look there yet. Open a new terminal window.'}
            </p>
            {line && <>
                <pre className={styles.copy}>{line}</pre>
                <div className={settings.buttons}><Button onClick={copy}>{copied ? 'Copied' : 'Copy the line'}</Button></div>
            </>}
        </div>
    );
}
