import { useEffect, useEffectEvent, useRef } from 'react';
import { commandFor, runsOn } from '../commands';
import { isMac } from '../platform';
import { isShortcutBlocked } from '../shortcuts';
import type { Direction } from './useActivePhoto';

/** What the keys of the main screen do. */
export interface ShortcutActions {
    openCommandBox: () => void;
    openShortcuts: () => void;
    openGuide: () => void;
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
    /** C: several photos side by side. */
    compare: () => void;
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
        // F1 types nothing, so it needs no Command key on a Mac.
        const fromText = !!command?.fromText && (e.metaKey || !isMac() || e.key === 'F1');
        if (isShortcutBlocked(e, { withModifier: chord, overPages: command?.overPages, fromText, overDialogs: command?.overDialogs })) {
            console.debug('[shortcuts] ignored: a text box or dialog has the keyboard');
            return;
        }
        if (!command) return;
        // On a button or a link, Enter is that control's own.
        if (command.id === 'go.open' && e.target instanceof Element
            && e.target.closest('button, a, summary, [role="button"]')) return;
        // Without this the web view would scroll, select the page or zoom the whole window.
        // F1 opens the help of the web view.
        if (chord || e.key.startsWith('Arrow') || e.key === 'F1') e.preventDefault();
        if (runsOn(command, e)) command.run?.(actions);
    });

    // Edit, Select All of the Mac's menu tells the web view to select the text of
    // the page and sends no key. The page hears of it only as a selection that
    // starts without a pointer being down.
    const pointer = useRef(false);
    const onSelectStart = useEffectEvent((e: Event) => {
        const target = e.target instanceof Node && !(e.target instanceof Element) ? e.target.parentElement : e.target;
        if (pointer.current || (target instanceof Element && target.closest('input, textarea, [contenteditable]'))) return;
        if (document.querySelector('[aria-modal="true"], [role="menu"], [data-takes-keys]')) return;
        e.preventDefault();
        actions.selectAll();
    });

    useEffect(() => {
        const handler = (e: KeyboardEvent) => onKeyDown(e);
        const select = (e: Event) => onSelectStart(e);
        const down = () => { pointer.current = true; };
        const up = () => { pointer.current = false; };
        window.addEventListener('keydown', handler);
        document.addEventListener('selectstart', select);
        window.addEventListener('pointerdown', down, true);
        window.addEventListener('pointerup', up, true);
        window.addEventListener('pointercancel', up, true);
        return () => {
            window.removeEventListener('keydown', handler);
            document.removeEventListener('selectstart', select);
            window.removeEventListener('pointerdown', down, true);
            window.removeEventListener('pointerup', up, true);
            window.removeEventListener('pointercancel', up, true);
        };
    }, []);
}
