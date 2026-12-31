import { useEffect, useEffectEvent } from 'react';
import { commandFor } from '../commands';
import { isShortcutBlocked } from '../shortcuts';
import type { Direction } from './useActivePhoto';

/** What the keys of the main screen do. */
export interface ShortcutActions {
    undo: () => void;
    redo: () => void;
    toggleAIPanel: () => void;
    togglePick: () => void;
    reject: () => void;
    /** Takes pick and reject away. */
    unflag: () => void;
    rate: (stars: number) => void;
    clearRating: () => void;
    /** Shift with P, X or 1 to 5: marks and moves on to the next photo. */
    pickAndNext: () => void;
    rejectAndNext: () => void;
    rateAndNext: (stars: number) => void;
    move: (direction: Direction) => void;
    /** Shift and an arrow: moves and selects everything on the way. */
    extend: (direction: Direction) => void;
    selectAll: () => void;
    /** Cmd or Ctrl with plus or minus: larger or smaller cells. */
    resizeCells: (steps: number) => void;
    /** Selects only the current photo again. */
    collapseSelection: () => void;
    togglePanels: () => void;
    showGrid: () => void;
    showCull: () => void;
    /** Enter: looks at the current photo large. */
    open: () => void;
    /** Escape: goes back from there. */
    back: () => void;
}

/**
 * Listens for the shortcuts of the main screen, which are listed in commands.ts.
 * The application menu (main.go) owns the Cmd/Ctrl keys of its own entries, so
 * none of those is listened for here, and useZoom has its own.
 */
export function useShortcuts(actions: ShortcutActions): void {
    const onKeyDown = useEffectEvent((e: KeyboardEvent) => {
        const command = commandFor(e, c => !!c.run);
        const chord = !!command?.keys?.[0].startsWith('mod+');
        // In a text box or behind a dialog every key stays what it is there.
        if (isShortcutBlocked(e, { withModifier: chord })) {
            console.debug('[shortcuts] ignored: a text box or dialog has the keyboard');
            return;
        }
        if (!command) return;
        // On a button or a link, Enter is that control's own.
        if (command.id === 'go.open' && e.target instanceof Element
            && e.target.closest('button, a, summary, [role="button"]')) return;
        // Without this the web view would scroll, select the page or zoom the whole window.
        if (chord || e.key.startsWith('Arrow')) e.preventDefault();
        command.run?.(actions);
    });

    useEffect(() => {
        const handler = (e: KeyboardEvent) => onKeyDown(e);
        window.addEventListener('keydown', handler);
        return () => window.removeEventListener('keydown', handler);
    }, []);
}
