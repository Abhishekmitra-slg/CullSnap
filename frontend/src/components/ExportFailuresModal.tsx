import { useRef } from 'react';
import { AlertTriangle } from 'lucide-react';
import { model } from '../../wailsjs/go/models';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import styles from './ExportFailuresModal.module.css';

interface ExportFailuresModalProps {
    exportedCount: number;
    failures: model.ExportFailure[];
    /** Set when the export could not run at all, so there is no per-file list. */
    fatalError?: string;
    onClose: () => void;
}


/** Lists every file that failed to export. alert() cannot be used: it does nothing in the Wails webview. */
export function ExportFailuresModal({ exportedCount, failures, fatalError, onClose }: ExportFailuresModalProps) {
    const total = exportedCount + failures.length;
    const close = useRef<HTMLButtonElement>(null);
    return (
        <Dialog
            alert
            title={fatalError ? 'Export failed' : `${failures.length} of ${total} ${total === 1 ? 'file' : 'files'} not exported`}
            icon={<AlertTriangle size={16} />}
            description={<span className={styles.summary}>{fatalError ?? 'The files below are still selected, so you can export them again.'}</span>}
            onClose={onClose}
            initialFocus={close}
            footer={<Button ref={close} kind="primary" onClick={onClose}>Close</Button>}
        >
            {failures.length > 0 && (
                <ul className={styles.list}>
                    {failures.map((f, i) => (
                        <li key={i} title={f.path}>
                            <strong>{baseName(f.path)}</strong>
                            <span>{f.reason}</span>
                        </li>
                    ))}
                </ul>
            )}
        </Dialog>
    );
}
