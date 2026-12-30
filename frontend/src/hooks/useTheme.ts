import { useLayoutEffect, useState } from 'react';

/**
 * Holds the colour theme. It is set on <html>, not on the app's own element,
 * because menus and dialogs may be drawn outside of that one.
 */
export function useTheme(): [string, (theme: string) => void] {
    const [theme, setTheme] = useState('dark');
    useLayoutEffect(() => {
        document.documentElement.dataset.theme = theme;
    }, [theme]);
    return [theme, setTheme];
}
