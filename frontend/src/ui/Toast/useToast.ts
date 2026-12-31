import {useEffect, useRef} from 'react';
import {toast, type ToastMessage} from './toast';

/**
 * Shows a toast for as long as a message is given. dismiss is called when the
 * person closes it or its time is up, so that the owner forgets the message.
 */
export function useToast(message: ToastMessage | null, dismiss: () => void): void {
    const latest = useRef({message, dismiss});
    useEffect(() => {
        latest.current = {message, dismiss};
    });
    // The same words and buttons are the same toast, whatever object carries them.
    const key = message && JSON.stringify(
        [message.kind, message.title, message.detail, message.action?.label, message.otherAction?.label]);

    useEffect(() => {
        const {message} = latest.current;
        if (key === null || !message) return;
        // Closing it here, because the message changed, is not the person's doing.
        let replaced = false;
        // A button does what the newest message says, which may know more than the
        // one that was there when the toast appeared.
        const current = (which: 'action' | 'otherAction') => message[which] && {
            label: message[which].label,
            onClick: () => latest.current.message?.[which]?.onClick(),
        };
        const id = toast.show({
            ...message,
            action: current('action'),
            otherAction: current('otherAction'),
            onClose: () => { if (!replaced) latest.current.dismiss(); },
        });
        return () => {
            replaced = true;
            toast.close(id);
        };
    }, [key]);
}
