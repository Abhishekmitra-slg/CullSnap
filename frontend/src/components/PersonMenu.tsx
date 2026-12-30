import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

interface Props {
    /** Corner of the menu in the window. It is moved if the menu would not fit there. */
    x: number;
    y: number;
    label: string;
    onRename: () => void;
    onMerge: () => void;
    onHide: () => void;
    onClose: () => void;
}

const windowMargin = 8;

/** Menu for one person in the AI panel. */
export function PersonMenu({ x, y, label, onRename, onMerge, onHide, onClose }: Props) {
    const menuRef = useRef<HTMLDivElement>(null);
    const [position, setPosition] = useState({ left: x, top: y });

    useLayoutEffect(() => {
        const menu = menuRef.current;
        if (!menu) return;
        const { width, height } = menu.getBoundingClientRect();
        setPosition({
            left: Math.max(windowMargin, Math.min(x, window.innerWidth - width - windowMargin)),
            top: Math.max(windowMargin, Math.min(y, window.innerHeight - height - windowMargin)),
        });
    }, [x, y]);

    // Return the focus, so that keyboard users continue where they were, unless the
    // action moved it, as renaming does.
    useEffect(() => {
        const opener = document.activeElement as HTMLElement | null;
        menuRef.current?.querySelector('button')?.focus();
        return () => {
            if (document.activeElement === document.body) opener?.focus?.();
        };
    }, []);

    useEffect(() => {
        const closeOutside = (e: Event) => {
            if (!menuRef.current?.contains(e.target as Node)) onClose();
        };
        window.addEventListener('pointerdown', closeOutside);
        window.addEventListener('scroll', closeOutside, true);
        window.addEventListener('resize', onClose);
        return () => {
            window.removeEventListener('pointerdown', closeOutside);
            window.removeEventListener('scroll', closeOutside, true);
            window.removeEventListener('resize', onClose);
        };
    }, [onClose]);

    const moveFocus = (e: React.KeyboardEvent) => {
        // The window would take arrows, letters and digits as photo shortcuts. Escape
        // goes on to the panel, which closes the menu.
        if (e.key !== 'Escape') e.stopPropagation();
        if (e.key === 'Tab') onClose();
        if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
        e.preventDefault();
        const items = Array.from(menuRef.current?.querySelectorAll('button') ?? []);
        const current = items.indexOf(document.activeElement as HTMLButtonElement);
        const step = e.key === 'ArrowDown' ? 1 : -1;
        items[(current + step + items.length) % items.length]?.focus();
    };

    const item = (text: string, action: () => void) => (
        <button role="menuitem" className="ai-context-menu-item" onClick={() => { onClose(); action(); }}>
            {text}
        </button>
    );

    // The AI panel has a CSS transform and hides what sticks out of it. Inside the
    // panel, the menu would be placed relative to it and end up out of sight.
    return createPortal(
        <div ref={menuRef} role="menu" aria-label={label} className="ai-context-menu" data-theme="dark" style={position} onKeyDown={moveFocus}>
            {item('Rename', onRename)}
            {item('Merge with...', onMerge)}
            {item('Hide from filter', onHide)}
        </div>,
        document.body,
    );
}
