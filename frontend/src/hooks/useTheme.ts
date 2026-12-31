import { useCallback, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import { SaveTheme } from '../../wailsjs/go/app/App';
import {
    WindowSetDarkTheme, WindowSetLightTheme, WindowSetSystemDefaultTheme,
} from '../../wailsjs/runtime/runtime';
import { savedChoice, systemTheme, watchSystemTheme, type Theme, type ThemeChoice } from '../theme';

// The title bar, which only Windows lets a program colour. Elsewhere these do nothing.
function colourTitleBar(choice: ThemeChoice) {
    try {
        if (choice === 'system') WindowSetSystemDefaultTheme();
        else if (choice === 'light') WindowSetLightTheme();
        else WindowSetDarkTheme();
    } catch (e) {
        console.error('[theme] failed to colour the title bar:', e);
    }
}

/**
 * Holds the colour theme. It is set on <html>, not on the app's own element,
 * because menus and dialogs may be drawn outside of that one.
 */
export function useTheme(): { choice: ThemeChoice; theme: Theme; setChoice: (choice: ThemeChoice) => void } {
    const [choice, setState] = useState<ThemeChoice>(() => savedChoice() ?? 'dark');
    const system = useSyncExternalStore(watchSystemTheme, systemTheme);
    const theme = choice === 'system' ? system : choice;
    // Without having read what was saved, only a new choice may overwrite it.
    const maySave = useRef(savedChoice() !== null);

    useLayoutEffect(() => {
        document.documentElement.dataset.theme = theme;
        colourTitleBar(choice);
        if (!maySave.current) return;
        Promise.resolve(SaveTheme(choice, theme))
            .catch(e => console.error('[theme] failed to save the theme:', e));
    }, [choice, theme]);

    const setChoice = useCallback((next: ThemeChoice) => {
        maySave.current = true;
        setState(next);
    }, []);

    return { choice, theme, setChoice };
}
