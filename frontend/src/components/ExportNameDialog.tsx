import { useRef } from 'react';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import styles from './ExportNameDialog.module.css';

interface ExportNameDialogProps {
    folderName: string;
    onChange: (folderName: string) => void;
    onConfirm: () => void;
    onClose: () => void;
}

/** Asks what the new folder of an export is to be called. */
export function ExportNameDialog({ folderName, onChange, onConfirm, onClose }: ExportNameDialogProps) {
    const input = useRef<HTMLInputElement>(null);
    const valid = folderName.trim() !== '';
    return (
        <Dialog
            title="Name Export Folder"
            size="small"
            onClose={onClose}
            initialFocus={input}
            footer={(
                <>
                    <Button onClick={onClose}>Cancel</Button>
                    <Button kind="primary" disabled={!valid} onClick={onConfirm}>Export</Button>
                </>
            )}
        >
            <input
                ref={input}
                className={styles.name}
                aria-label="Folder name"
                type="text"
                value={folderName}
                onChange={e => onChange(e.target.value)}
                onKeyDown={e => {
                    if (e.key === 'Enter' && valid) onConfirm();
                }}
            />
        </Dialog>
    );
}
