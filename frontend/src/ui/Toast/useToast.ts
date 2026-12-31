import {useEffect, useRef} from 'react';
import {toast, type ToastMessage} from './toast';

/**
 * Shows a toast for as long as a message is given. dismiss is called when the
 * person closes it or its time is up, so that the owner forgets the message.
 */
export function useToast(message: ToastMessage | null, dismiss: () => void): void {
    // The same words about the same thing are the same toast, whatever object carries them.
    const key = message && JSON.stringify([
        message.kind, message.title, message.detail, message.about, message.action?.label, message.otherAction?.label,
    ]);
    // What may change while the toast stays where it is.
    const live = message && JSON.stringify(
        [message.shown?.on, message.action?.disabled, message.otherAction?.disabled]);
    const open = useRef<{live: string | null; update: () => void} | null>(null);
    const latest = useRef({message, dismiss, live: null as string | null});
    useEffect(() => {
        latest.current = {message, dismiss, live};
    });

    useEffect(() => {
        if (key === null || !latest.current.message) return;
        // Closing it here, because the message changed, is not the person's doing.
        let replaced = false;
        const onClose = () => { if (!replaced) latest.current.dismiss(); };
        // Buttons and tell do what the newest message says, which may know more
        // than the one that was there when the toast appeared.
        const built = (): ToastMessage => {
            const message = latest.current.message as ToastMessage;
            const current = (which: 'action' | 'otherAction') => message[which] && {
                ...message[which],
                onClick: () => latest.current.message?.[which]?.onClick(),
            };
            return {
                ...message,
                action: current('action'),
                otherAction: current('otherAction'),
                shown: message.shown && {on: message.shown.on, tell: () => latest.current.message?.shown?.tell()},
                onClose,
            };
        };
        const id = toast.show(built());
        open.current = {live: latest.current.live, update: () => toast.update(id, built())};
        return () => {
            replaced = true;
            open.current = null;
            toast.close(id);
        };
    }, [key]);

    useEffect(() => {
        if (live === null || !open.current || open.current.live === live) return;
        open.current.live = live;
        open.current.update();
    }, [live]);
}
