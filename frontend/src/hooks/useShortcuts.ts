import { useEffect, useEffectEvent } from 'react';
import { isShortcutBlocked } from '../shortcuts';
import type { Direction } from './useActivePhoto';

/** What the keys of the main screen do. */
export interface ShortcutActions {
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

const ARROWS = new Set<string>(['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown']);

/**
 * Listens for the shortcuts of the main screen. The application menu (main.go) owns the
 * Cmd/Ctrl keys of its own entries, so none of those is listened for here.
 */
export function useShortcuts(actions: ShortcutActions): void {
    const onKeyDown = useEffectEvent((e: KeyboardEvent) => {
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
        // A held key would mark photos that were never looked at, as each mark can
        // move on to the next one.
        const marks = /^[spxu0-5]$/.test(key) || /^Digit[0-9]$/.test(e.code);
        if (marks && e.repeat) return;
        // With Shift a digit key types a sign that depends on the keyboard. Where
        // it types the digit itself, as on a French one, Shift is how to rate.
        const shiftedStar = e.shiftKey && !/^[0-9]$/.test(e.key) ? /^Digit([1-5])$/.exec(e.code)?.[1] : undefined;
        if (shiftedStar) {
            actions.rateAndNext(parseInt(shiftedStar, 10));
        } else if (e.shiftKey && (key === 's' || key === 'p')) {
            actions.pickAndNext();
        } else if (e.shiftKey && key === 'x') {
            actions.rejectAndNext();
        } else if (key === 'a' || key === 'i') {
            actions.toggleAIPanel();
        } else if (key === 's' || key === 'p') {
            actions.togglePick();
        } else if (key === 'x') {
            actions.reject();
        } else if (key === 'u') {
            actions.unflag();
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
