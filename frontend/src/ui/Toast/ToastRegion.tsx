import {useEffect, useRef} from 'react';
import {Toast as Base} from '@base-ui/react/toast';
import {CircleAlert, CircleCheck, Info, X} from 'lucide-react';
import {toastManager, type ToastData} from './toast';
import styles from './Toast.module.css';

const icons = {info: Info, success: CircleCheck, error: CircleAlert};

// Says that a toast is on screen. One over the limit is kept, but not shown.
function useShown(shown: ToastData['shown'], limited: boolean) {
    const tell = useRef(shown?.tell);
    useEffect(() => {
        tell.current = shown?.tell;
    });
    const on = shown?.on;
    useEffect(() => {
        if (on !== undefined && !limited) tell.current?.();
    }, [on, limited]);
}

function Toast({item}: {item: ReturnType<typeof Base.useToastManager>['toasts'][number]}) {
    const kind = item.type as keyof typeof icons;
    const Icon = icons[kind];
    const {action, otherAction, shown} = (item.data ?? {}) as ToastData;
    useShown(shown, Boolean(item.limited));

    return (
        <Base.Root toast={item} className={`${styles.toast} ${styles[kind]}`}>
            <Icon className={styles.icon} size={16} strokeWidth={1.5} aria-hidden="true" />
            <div className={styles.text}>
                <Base.Title className={styles.title} />
                <Base.Description className={styles.detail} />
                {action && (
                    <div className={styles.answers}>
                        <Base.Action className={styles.action} disabled={action.disabled} onClick={action.onClick}>
                            {action.label}
                        </Base.Action>
                        {otherAction && (
                            <button
                                type="button"
                                className={styles.action}
                                disabled={otherAction.disabled}
                                onClick={otherAction.onClick}
                            >
                                {otherAction.label}
                            </button>
                        )}
                    </div>
                )}
            </div>
            <Base.Close className={styles.close} aria-label="Dismiss">
                <X size={14} strokeWidth={1.5} />
            </Base.Close>
        </Base.Root>
    );
}

function Toasts() {
    const {toasts} = Base.useToastManager();
    return toasts.map(item => <Toast key={item.id} item={item} />);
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
