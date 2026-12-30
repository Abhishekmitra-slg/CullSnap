import { useEffect, useEffectEvent } from 'react';
import { isShortcutBlocked } from '../shortcuts';
import type { Direction } from './useActivePhoto';

/** What the keys of the main screen do. */
export interface ShortcutActions {
    openSettings: () => void;
    toggleAIPanel: () => void;
    togglePick: () => void;
    rate: (stars: number) => void;
    move: (direction: Direction) => void;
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
        if (isShortcutBlocked(e)) {
            console.debug('[shortcuts] ignored: a text box or dialog has the keyboard');
            return;
        }
        if (e.key === 'a' || e.key === 'A') {
            actions.toggleAIPanel();
        } else if (e.key === 's' || e.key === 'S') {
            actions.togglePick();
        } else if (ARROWS.has(e.key)) {
            e.preventDefault();
            actions.move(e.key as Direction);
        } else if (e.key >= '1' && e.key <= '5') {
            actions.rate(parseInt(e.key, 10));
        }
    });

    useEffect(() => {
        const handler = (e: KeyboardEvent) => onKeyDown(e);
        window.addEventListener('keydown', handler);
        return () => window.removeEventListener('keydown', handler);
    }, []);
}
