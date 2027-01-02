import {useId, useLayoutEffect, useRef, useState, type KeyboardEvent} from 'react';
import {Button} from '../ui/Button/Button';
import {matching, mentionAt, mentionedPhotos, type NamedPhoto} from './mentions';
import styles from './assistant.module.css';

export interface ComposerProps {
    name: string;
    /** While the assistant works, the next question can be written but not sent. */
    busy: boolean;
    /** The photos of the folder, which "@" lists. */
    photos?: readonly NamedPhoto[];
    /** mentioned holds the paths of the photos that the text names. */
    onSend: (text: string, mentioned: string[]) => void;
    /** A line under the field, such as what sending may still cost. */
    hint?: string;
    /** Why nothing can be sent now, in place of the field's hint. */
    blocked?: string;
    /** Escape: gives the focus back to the grid or the photo. */
    onLeave: () => void;
}

const NO_PHOTOS: readonly NamedPhoto[] = [];

/** The text field. It grows to six lines, then scrolls. */
export function Composer({name, busy, hint, blocked, photos = NO_PHOTOS, onSend, onLeave}: ComposerProps) {
    const [text, setText] = useState('');
    const [at, setAt] = useState<{start: number; query: string} | null>(null);
    const [marked, setMarked] = useState(0);
    const chosen = useRef(new Map<string, string>());
    const caret = useRef<number | null>(null);
    const list = useId();
    const matches = at ? matching(photos, at.query) : [];
    const current = Math.min(marked, matches.length - 1);
    const field = useRef<HTMLTextAreaElement>(null);

    useLayoutEffect(() => {
        const el = field.current;
        if (!el) return;
        if (caret.current !== null) {
            el.setSelectionRange(caret.current, caret.current);
            caret.current = null;
        }
        el.style.height = 'auto';
        // In a tab that is not shown there is nothing to measure: one row then.
        el.style.height = el.scrollHeight ? `${el.scrollHeight}px` : ''; // CSS limits it
    }, [text]);

    const send = () => {
        if (busy || blocked || !text.trim()) return;
        onSend(text.trim(), mentionedPhotos(text, photos, chosen.current));
        chosen.current.clear();
        setAt(null);
        setText('');
    };
    const look = (el: HTMLTextAreaElement) => {
        setAt(mentionAt(el.value, el.selectionStart));
        setMarked(0);
    };
    const choose = (photo: NamedPhoto) => {
        if (!at) return;
        chosen.current.set(photo.name, photo.path);
        const before = `${text.slice(0, at.start)}${photo.name} `;
        caret.current = before.length;
        setText(before + text.slice(at.start + 1 + at.query.length));
        setAt(null);
    };
    const keyDown = (e: KeyboardEvent) => {
        // An input method finishes a word with Enter or leaves with Escape.
        // Safari says so by the key code 229 alone, after composing has ended.
        if (e.nativeEvent.isComposing || e.keyCode === 229) return;
        if (matches.length > 0) {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault();
                setMarked((current + (e.key === 'ArrowDown' ? 1 : matches.length - 1)) % matches.length);
                return;
            }
            if (e.key === 'Enter' || e.key === 'Tab' && !e.shiftKey) {
                e.preventDefault();
                choose(matches[current]);
                return;
            }
            if (e.key === 'Escape') {
                // Closes the list alone.
                e.preventDefault();
                e.stopPropagation();
                setAt(null);
                return;
            }
        }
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
        {matches.length > 0 && (
            <ul className={styles.mentions} id={list} role="listbox" aria-label="Photos">
                {matches.map((photo, i) => (
                    // The keys are handled in the field, which keeps the focus.
                    // eslint-disable-next-line jsx-a11y-x/click-events-have-key-events
                    <li key={photo.path} id={`${list}-${i}`} role="option" aria-selected={i === current}
                        onMouseDown={e => e.preventDefault()} onClick={() => choose(photo)}>{photo.name}</li>
                ))}
            </ul>
        )}
        <div className={styles.composer}>
            <textarea ref={field} rows={1} value={text} aria-label={`Ask ${name}`} placeholder={blocked ?? `Ask ${name}`}
                aria-autocomplete="list" aria-controls={matches.length > 0 ? list : undefined}
                aria-activedescendant={matches.length > 0 ? `${list}-${current}` : undefined}
                onChange={e => { setText(e.target.value); look(e.target); }} onBlur={() => setAt(null)} onKeyDown={keyDown} />
            <Button size="small" onClick={send} aria-disabled={busy || !!blocked || !text.trim()}>Send</Button>
        </div>
        {hint && <p className={styles.note}>{hint}</p>}
        </div>
    );
}
