import { useState } from 'react';
import { reportError } from '../errorLog';
import styles from './AboutModal.module.css';

type Licence = (typeof import('./licences.json'))[number];

/**
 * The licences of what is built into the app, which most of them require to go
 * along with it: the parts of the window, then the Go code of the program. The texts are loaded only when asked for, to keep them
 * out of what the app reads at its start.
 */
export function Licences() {
    const [list, setList] = useState<Licence[] | null>(null);
    const [failed, setFailed] = useState(false);

    const load = () => {
        if (list) return;
        setFailed(false);
        Promise.all([import('./licences.json'), import('./licences-go.json')])
            .then(([window, program]) => setList([...window.default, ...program.default]))
            .catch(err => {
                setFailed(true);
                reportError('Loading the licences', err);
            });
    };

    return (
        <details className={styles.licences} onToggle={event => { if (event.currentTarget.open) load(); }}>
            <summary className={styles.heading}>Licences</summary>
            {failed && <p role="alert">The licences could not be loaded.</p>}
            {list?.map(entry => (
                <details key={entry.name} className={styles.licence}>
                    <summary>{entry.name} {entry.version} ({entry.license})</summary>
                    <pre className={styles.text}>{entry.text}</pre>
                </details>
            ))}
        </details>
    );
}
