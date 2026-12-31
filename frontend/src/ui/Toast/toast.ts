import {Toast as Base} from '@base-ui/react/toast';

/** What a toast says. */
export interface ToastMessage {
    title: string;
    detail?: string;
    kind?: 'info' | 'success' | 'error';
    action?: {label: string; onClick: () => void};
    /** Milliseconds. Errors stay until closed, others 5 seconds, unless given. */
    duration?: number;
    /** Called once the toast has gone, however it went. */
    onClose?: () => void;
}

/** The queue that ToastRegion shows. */
export const toastManager = Base.createToastManager();

const options = ({title, detail, kind = 'info', action, duration, onClose}: ToastMessage) => ({
    title,
    description: detail,
    type: kind,
    // 0 means until closed.
    timeout: duration ?? (kind === 'error' ? 0 : 5000),
    actionProps: action && {children: action.label, onClick: action.onClick},
    onClose,
});

/** Short messages that need no answer. Works outside React components too. */
export const toast = {
    show: (message: ToastMessage): string => toastManager.add(options(message)),
    update: (id: string, message: ToastMessage): void => toastManager.update(id, options(message)),
    close: (id: string): void => toastManager.close(id),
};
