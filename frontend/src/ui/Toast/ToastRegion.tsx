import {Toast as Base} from '@base-ui/react/toast';
import {CircleAlert, CircleCheck, Info, X} from 'lucide-react';
import {toastManager, type ToastAction} from './toast';
import styles from './Toast.module.css';

const icons = {info: Info, success: CircleCheck, error: CircleAlert};

function Toasts() {
    const {toasts} = Base.useToastManager();
    return toasts.map(item => {
        const kind = item.type as keyof typeof icons;
        const Icon = icons[kind];
        const other = (item.data as {otherAction?: ToastAction} | undefined)?.otherAction;
        return (
            <Base.Root key={item.id} toast={item} className={`${styles.toast} ${styles[kind]}`}>
                <Icon className={styles.icon} size={16} strokeWidth={1.5} aria-hidden="true" />
                <div className={styles.text}>
                    <Base.Title className={styles.title} />
                    <Base.Description className={styles.detail} />
                </div>
                {item.actionProps && <Base.Action className={styles.action} />}
                {other && (
                    <button type="button" className={styles.action} onClick={other.onClick}>{other.label}</button>
                )}
                <Base.Close className={styles.close} aria-label="Dismiss">
                    <X size={14} strokeWidth={1.5} />
                </Base.Close>
            </Base.Root>
        );
    });
}

/**
 * Where the toasts appear, bottom right, at most three at a time. Their time stops
 * while they are pointed at or focused, and while the window is in the background.
 */
export function ToastRegion() {
    return (
        <Base.Provider toastManager={toastManager} limit={3}>
            <Base.Portal>
                <Base.Viewport className={styles.viewport}>
                    <Toasts />
                </Base.Viewport>
            </Base.Portal>
        </Base.Provider>
    );
}
