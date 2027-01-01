import { isCovered, isTextField } from '../shortcuts';
import { useBackendEvent } from './useBackendEvent';

/**
 * Undo and Redo of the Mac's Edit menu (internal/macmenu). In a text box they
 * undo typing, as the menu's own entries would; elsewhere they are the app's
 * undo and redo, which wait behind a dialog like their keys do.
 */
export function useEditMenu(actions: { undo: () => void; redo: () => void }): void {
    const choose = (way: 'undo' | 'redo') => {
        if (isTextField(document.activeElement)) {
            // Deprecated, but the only way to undo typing from a script.
            document.execCommand(way);
            return;
        }
        if (!isCovered()) actions[way]();
    };
    useBackendEvent('menu:undo', () => choose('undo'));
    useBackendEvent('menu:redo', () => choose('redo'));
}
