import {useLayoutEffect, useRef, useState, type KeyboardEvent} from 'react';
import {Button} from '../ui/Button/Button';
import styles from './assistant.module.css';

export interface ComposerProps {
    name: string;
    /** While the assistant works, the next question can be written but not sent. */
    busy: boolean;
    onSend: (text: string) => void;
    /** A line under the field, such as what sending may still cost. */
    hint?: string;
    /** Why nothing can be sent now, in place of the field's hint. */
    blocked?: string;
    /** Escape: gives the focus back to the grid or the photo. */
    onLeave: () => void;
}

/** The text field. It grows to six lines, then scrolls. */
export function Composer({name, busy, hint, blocked, onSend, onLeave}: ComposerProps) {
    const [text, setText] = useState('');
    const field = useRef<HTMLTextAreaElement>(null);

    useLayoutEffect(() => {
        const el = field.current;
        if (!el) return;
        el.style.height = 'auto';
        // In a tab that is not shown there is nothing to measure: one row then.
        el.style.height = el.scrollHeight ? `${el.scrollHeight}px` : ''; // CSS limits it
    }, [text]);

    const send = () => {
        if (busy || blocked || !text.trim()) return;
        onSend(text.trim());
        setText('');
    };
    const keyDown = (e: KeyboardEvent) => {
        // An input method finishes a word with Enter or leaves with Escape.
        // Safari says so by the key code 229 alone, after composing has ended.
        if (e.nativeEvent.isComposing || e.keyCode === 229) return;
        if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            send();
        } else if (e.key === 'Escape') {
            // Escape here leaves the field and nothing else: it must not also
            // close Settings or People behind the inspector.
            e.preventDefault();
            e.stopPropagation();
            onLeave();
        }
    };
    return (
        <div className={styles.composerArea} data-composer>
        <div className={styles.composer}>
            <textarea ref={field} rows={1} value={text} aria-label={`Ask ${name}`} placeholder={blocked ?? `Ask ${name}`}
                onChange={e => setText(e.target.value)} onKeyDown={keyDown} />
            <Button size="small" onClick={send} aria-disabled={busy || !!blocked || !text.trim()}>Send</Button>
        </div>
        {hint && <p className={styles.note}>{hint}</p>}
        </div>
    );
}
