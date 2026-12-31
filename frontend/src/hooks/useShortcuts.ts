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
    /** Shift and an arrow: moves and selects everything on the way. */
    extend: (direction: Direction) => void;
    selectAll: () => void;
    /** Cmd or Ctrl with plus or minus: larger or smaller cells. */
    resizeCells: (steps: number) => void;
    /** Selects only the current photo again. */
    collapseSelection: () => void;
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
        // Cmd+A and Cmd+D select all and only the current photo. In a text box
        // or behind a dialog they stay what they are there.
        const chord = (e.metaKey || e.ctrlKey) && !e.altKey ? e.key.toLowerCase() : '';
        if ((chord === 'a' || chord === 'd') && !isShortcutBlocked(e, { withModifier: true })) {
            e.preventDefault();
            if (chord === 'a') actions.selectAll();
            else actions.collapseSelection();
            return;
        }
        if ((chord === '=' || chord === '+' || chord === '-') && !isShortcutBlocked(e, { withModifier: true })) {
            // Without this the web view would zoom the whole window.
            e.preventDefault();
            actions.resizeCells(chord === '-' ? -1 : 1);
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
            if (e.shiftKey) actions.extend(e.key as Direction);
            else actions.move(e.key as Direction);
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
