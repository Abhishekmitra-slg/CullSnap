import { useEffect, useEffectEvent } from 'react';
import { isShortcutBlocked } from '../shortcuts';
import type { Direction } from './useActivePhoto';

/** What the keys of the main screen do. */
export interface ShortcutActions {
    openSettings: () => void;
    toggleAIPanel: () => void;
    togglePick: () => void;
    rate: (stars: number) => void;
    clearRating: () => void;
    move: (direction: Direction) => void;
    toggleSidebar: () => void;
    togglePanels: () => void;
    showGrid: () => void;
    showCull: () => void;
    /** Enter: looks at the current photo large. */
    open: () => void;
    /** Escape: goes back from there. */
    back: () => void;
}

const ARROWS = new Set<string>(['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown']);

/** Listens for the shortcuts of the main screen. */
export function useShortcuts(actions: ShortcutActions): void {
    const onKeyDown = useEffectEvent((e: KeyboardEvent) => {
        // Cmd+, or Ctrl+, → Settings
        if ((e.metaKey || e.ctrlKey) && e.key === ',') {
            e.preventDefault();
            actions.openSettings();
            return;
        }
        // Cmd+I or Ctrl+I → Toggle AI Panel
        if ((e.metaKey || e.ctrlKey) && (e.key === 'i' || e.key === 'I')) {
            e.preventDefault();
            actions.toggleAIPanel();
            return;
        }
        // Cmd+B or Ctrl+B → Toggle sidebar
        if ((e.metaKey || e.ctrlKey) && (e.key === 'b' || e.key === 'B')) {
            e.preventDefault();
            actions.toggleSidebar();
            return;
        }
        if (isShortcutBlocked(e)) {
            console.debug('[shortcuts] ignored: a text box or dialog has the keyboard');
            return;
        }
        const key = e.key.toLowerCase();
        if (key === 'a' || key === 'i') {
            actions.toggleAIPanel();
        } else if (key === 's' || key === 'p') {
            actions.togglePick();
        } else if (key === 'g') {
            actions.showGrid();
        } else if (key === 'e') {
            actions.showCull();
        } else if (key === 'h') {
            actions.togglePanels();
        } else if (e.key === 'Enter') {
            // On a button or a link, Enter is that control's own.
            if (e.target instanceof Element && e.target.closest('button, a, summary, [role="button"]')) return;
            actions.open();
        } else if (e.key === 'Escape') {
            actions.back();
        } else if (ARROWS.has(e.key)) {
            e.preventDefault();
            actions.move(e.key as Direction);
        } else if (e.key >= '1' && e.key <= '5') {
            actions.rate(parseInt(e.key, 10));
        } else if (e.key === '0') {
            actions.clearRating();
        }
    });

    useEffect(() => {
        const handler = (e: KeyboardEvent) => onKeyDown(e);
        window.addEventListener('keydown', handler);
        return () => window.removeEventListener('keydown', handler);
    }, []);
}
