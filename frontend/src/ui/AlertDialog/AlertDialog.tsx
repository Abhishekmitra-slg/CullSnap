import {useRef, type ReactNode} from 'react';
import {AlertDialog as Base} from '@base-ui/react/alert-dialog';
import {Button} from '../Button/Button';
import styles from '../Dialog/Dialog.module.css';

interface AlertDialogProps {
    title: string;
    description: ReactNode;
    confirmLabel: string;
    /**
     * Only for what can't be taken back, such as deleting data. A move that can be
     * undone is not one: red would cry wolf.
     */
    danger?: boolean;
    onConfirm: () => void;
    onClose: () => void;
}

/**
 * A question before something is done. Escape cancels, a click outside does nothing,
 * and Cancel has the focus, so that Enter alone never confirms.
 */
export function AlertDialog({title, description, confirmLabel, danger, onConfirm, onClose}: AlertDialogProps) {
    const cancel = useRef<HTMLButtonElement>(null);
    return (
        <Base.Root open onOpenChange={open => { if (!open) onClose(); }}>
            <Base.Portal>
                <Base.Backdrop className={styles.backdrop} />
                <Base.Popup className={`${styles.popup} ${styles.small}`} aria-modal="true" initialFocus={cancel}>
                    <Base.Title className={styles.title}>{title}</Base.Title>
                    <Base.Description>{description}</Base.Description>
                    <div className={styles.footer}>
                        <Button ref={cancel} onClick={onClose}>Cancel</Button>
                        <Button kind={danger ? 'danger' : 'primary'} onClick={onConfirm}>{confirmLabel}</Button>
                    </div>
                </Base.Popup>
            </Base.Portal>
        </Base.Root>
    );
}
