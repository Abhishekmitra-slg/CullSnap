import { AlertTriangle } from 'lucide-react';
import { model } from '../../wailsjs/go/models';

interface ExportFailuresModalProps {
    exportedCount: number;
    failures: model.ExportFailure[];
    /** Set when the export could not run at all, so there is no per-file list. */
    fatalError?: string;
    onClose: () => void;
}

const baseName = (path: string) => path.split(/[\\/]/).pop() || path;

/** Lists every file that failed to export. alert() cannot be used: it does nothing in the Wails webview. */
export function ExportFailuresModal({ exportedCount, failures, fatalError, onClose }: ExportFailuresModalProps) {
    const total = exportedCount + failures.length;
    return (
        <div className="export-name-dialog">
            <div
                className="export-name-dialog-box export-failures-box"
                role="alertdialog"
                aria-modal="true"
                aria-labelledby="export-failures-title"
                aria-describedby="export-failures-summary"
                onKeyDown={e => { if (e.key === 'Escape') onClose(); }}
            >
                <h3 id="export-failures-title" className="export-failures-title">
                    <AlertTriangle size={16} />
                    {fatalError ? 'Export failed' : `${failures.length} of ${total} ${total === 1 ? 'file' : 'files'} not exported`}
                </h3>
                <p id="export-failures-summary" className="export-failures-summary">
                    {fatalError ?? 'The files below are still selected, so you can export them again.'}
                </p>
                {failures.length > 0 && (
                    <ul className="export-failures-list">
                        {failures.map((f, i) => (
                            <li key={i} title={f.path}>
                                <strong>{baseName(f.path)}</strong>
                                <span>{f.reason}</span>
                            </li>
                        ))}
                    </ul>
                )}
                <div className="export-name-dialog-actions">
                    <button className="btn btn-gradient" onClick={onClose} autoFocus>Close</button>
                </div>
            </div>
        </div>
    );
}
