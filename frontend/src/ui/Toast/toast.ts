import {Toast as Base} from '@base-ui/react/toast';

/** A button on a toast. */
export interface ToastAction {
    label: string;
    onClick: () => void;
    disabled?: boolean;
}

/** What a toast says. */
export interface ToastMessage {
    title: string;
    detail?: string;
    kind?: 'info' | 'success' | 'error';
    /** What the toast is about. With another value it comes to the front again, also with the same words. */
    about?: string;
    /**
     * tell is called while the toast is really on screen, not one of those waiting
     * for room: when it gets there, and again when on has another value.
     */
    shown?: {on: number; tell: () => void};
    action?: ToastAction;
    /** Only for a question with two answers: the other one. */
    otherAction?: ToastAction;
    /** Milliseconds. Errors stay until closed, others 5 seconds, unless given. */
    duration?: number;
    /** Called once the toast has gone, however it went. */
    onClose?: () => void;
}

/** What ToastRegion needs beyond the words. */
export type ToastData = Pick<ToastMessage, 'action' | 'otherAction' | 'shown'>;

/** The queue that ToastRegion shows. */
export const toastManager = Base.createToastManager();

const options = ({title, detail, kind = 'info', action, otherAction, shown, duration, onClose}: ToastMessage) => ({
    title,
    description: detail,
    type: kind,
    // 0 means until closed.
    timeout: duration ?? (kind === 'error' ? 0 : 5000),
    data: {action, otherAction, shown} satisfies ToastData,
    onClose,
});

/** Short messages that need no answer. Works outside React components too. */
export const toast = {
    show: (message: ToastMessage): string => toastManager.add(options(message)),
    update: (id: string, message: ToastMessage): void => toastManager.update(id, options(message)),
    close: (id: string): void => toastManager.close(id),
};
