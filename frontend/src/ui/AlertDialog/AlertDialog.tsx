import {useRef, useState, type ReactNode} from 'react';
import {AlertDialog as Base} from '@base-ui/react/alert-dialog';
import {clickedWithoutFocus} from '../../focusOpener';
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
    /** While what would be confirmed is not on screen yet. */
    confirmDisabled?: boolean;
    onConfirm: () => void;
    /** Other ways to say yes, such as which of two names to keep. */
    moreChoices?: {label: string; onConfirm: () => void}[];
    /** Shown below the description, such as an option of the action. */
    children?: ReactNode;
    /** The assistant whose request opened this dialog. */
    askedBy?: string;
    onClose: () => void;
}

/**
 * A question before something is done. Escape cancels, a click outside does nothing,
 * and Cancel has the focus, so that Enter alone never confirms.
 */
export function AlertDialog({title, description, confirmLabel, danger, confirmDisabled, onConfirm, moreChoices = [], children, askedBy, onClose}: AlertDialogProps) {
    const cancel = useRef<HTMLButtonElement>(null);
    const [opener] = useState(clickedWithoutFocus);
    return (
        <Base.Root open onOpenChange={open => { if (!open) onClose(); }}>
            <Base.Portal>
                <Base.Backdrop className={styles.backdrop} />
                <Base.Popup className={`${styles.popup} ${styles.small}`} aria-modal="true" initialFocus={cancel} {...(opener && {finalFocus: () => (opener.isConnected ? opener : true)})}>
                    <Base.Title className={styles.title}>{title}</Base.Title>
                    {askedBy && <p className={styles.askedBy}>{askedBy} asked for this.</p>}
                    <Base.Description>{description}</Base.Description>
                    {children}
                    <div className={styles.footer}>
                        <Button ref={cancel} onClick={onClose}>Cancel</Button>
                        {[{label: confirmLabel, onConfirm}, ...moreChoices].map((choice, i) => (
                            <Button key={i} kind={danger ? 'danger' : 'primary'} disabled={confirmDisabled} onClick={choice.onConfirm}>{choice.label}</Button>
                        ))}
                    </div>
                </Base.Popup>
            </Base.Portal>
        </Base.Root>
    );
}
