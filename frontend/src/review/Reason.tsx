// Why a photo is suggested, below it and never over it. Several suggestions are
// listed with their names, the newest first.
import {visible} from '../assistant/parseMarkdown';
import {caution, suggestedPhrase, type Row} from './rows';
import styles from './review.module.css';

export function Reason({rows}: {rows: readonly Row[]}) {
    if (rows.length === 0) return null;
    return (
        <ul className={styles.reasons} aria-label="Suggestions for this photo">
            {rows.map(row => (
                <li key={`${row.run} ${row.path}`}>
                    <span className={styles.what}>{row.by} suggests {suggestedPhrase(row)}</span>
                    {row.reason && <>: {visible(row.reason)}</>}
                    {caution(row) && <span className={styles.caution}> {caution(row)}.</span>}
                </li>
            ))}
        </ul>
    );
}
