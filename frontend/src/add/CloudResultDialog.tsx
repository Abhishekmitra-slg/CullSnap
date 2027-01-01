import { AlertTriangle } from 'lucide-react';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import { photosHere, type CloudResult } from './useImports';
import styles from './add.module.css';

// The reasons that the backend gives, in words.
function reasonText(reason: string): string {
    if (reason === 'exported_0_files' || reason === 'not_local') return 'not available on this computer (iCloud only)';
    if (reason === 'timeout') return 'timed out during export';
    if (reason === 'cancelled') return 'cancelled';
    return `failed (${reason})`;
}

function hint(reason: string): string {
    if (reason === 'exported_0_files' || reason === 'not_local') {
        return 'In Photos, open Settings, iCloud, choose “Download Originals to this Mac”, then try again.';
    }
    if (reason === 'timeout') return 'Some photos took too long. Try again: the ones that failed are tried again.';
    return '';
}

/** Which files of an album did not come, and what helps. */
export function CloudResultDialog({ result, onOpen, onRetry, onClose }: {
    result: CloudResult;
    onOpen: (path: string) => void;
    onRetry: () => void;
    onClose: () => void;
}) {
    const counts = new Map<string, number>();
    for (const e of result.errors) counts.set(e.reason, (counts.get(e.reason) ?? 0) + 1);
    const reasons = [...counts].sort((a, b) => b[1] - a[1]);
    const here = photosHere(result);
    const advice = reasons.length > 0 ? hint(reasons[0][0]) : '';
    return (
        <Dialog
            guide="cloud"
            title={`${result.failed} of ${result.total} files not downloaded`}
            icon={<AlertTriangle size={16} />}
            description={`From “${result.albumTitle}”. ${here} came through.`}
            onClose={onClose}
            footer={<>
                {result.path && here > 0 && <Button onClick={() => onOpen(result.path)}>Open the others</Button>}
                <Button onClick={onRetry}>Try again</Button>
                <Button kind="primary" onClick={onClose}>Close</Button>
            </>}
        >
            <div className={styles.tab}>
                {reasons.map(([reason, count]) => <p key={reason}>{count} {reasonText(reason)}</p>)}
                {advice && <p className={styles.box}>{advice}</p>}
                {here === 0 && (
                    <p className={styles.note}>Restarting Photos may help. With a large album, try a smaller one first.</p>
                )}
                <ul className={styles.list}>
                    {result.errors.map((e, i) => (
                        <li key={i} className={styles.row}>
                            <span className={styles.what}>{e.filename}</span>
                            <span className={styles.note}>{e.reason}</span>
                        </li>
                    ))}
                </ul>
            </div>
        </Dialog>
    );
}
