import { useEffect, useState } from 'react';
import { GetChangelog } from '../../wailsjs/go/app/App';
import { reportError } from '../errorLog';
import styles from './Guide.module.css';

/** What changed in each version, the newest first. */
export function Changes() {
    const [changelog, setChangelog] = useState('');
    useEffect(() => {
        GetChangelog().then(setChangelog).catch((e: unknown) => reportError('change log', e));
    }, []);
    if (!changelog) {
        return <p className={styles.loading}>Loading…</p>;
    }
    const blocks = changelog.split(/\n(?=## \[v)/);
    return (
        <div className={styles.log}>
            {blocks.map((block, i) => {
                const lines = block.split('\n');
                const headerLine = lines.find(l => l.startsWith('## ['));
                if (!headerLine) return null;
                const match = headerLine.match(/## \[(.+?)\] - (.+)/);
                if (!match) return null;
                const version = match[1];
                const date = match[2];
                const content = lines
                    .filter(l => !l.startsWith('## [') && !l.startsWith('# ') && !l.startsWith('<!--') && l.trim() !== '')
                    .join('\n');
                return (
                    <details key={version} open={i === 0} className={styles.release}>
                        <summary className={styles.version}>
                            {version} <span className={styles.date}>({date})</span>
                        </summary>
                        <div className={styles.changes}>
                            {content.split('\n').map((line, j) => {
                                if (line.startsWith('### ')) {
                                    return <h4 key={j} className={styles.kind}>{line.slice(4)}</h4>;
                                }
                                if (line.startsWith('- ')) {
                                    const text = line.slice(2).replace(/\*\(([^)]+)\)\*\s*/, '[$1] ');
                                    return <div key={j} className={styles.change}>• {text}</div>;
                                }
                                return null;
                            })}
                        </div>
                    </details>
                );
            })}
        </div>
    );
}
