// The colour theme: what the person chose, kept by the backend, and what that
// means on this computer right now.
import { GetTheme } from '../wailsjs/go/app/App';

export type ThemeChoice = 'dark' | 'light' | 'system';
export type Theme = 'dark' | 'light';

export const themeChoices: { value: ThemeChoice; label: string }[] = [
    { value: 'dark', label: 'Dark' },
    { value: 'light', label: 'Light' },
    { value: 'system', label: 'Follow system' },
];

/** The saved choice, or null until it is known. */
let saved: ThemeChoice | null = null;

export const savedChoice = () => saved;

const systemLight = () => window.matchMedia?.('(prefers-color-scheme: light)');

export const systemTheme = (): Theme => systemLight()?.matches ? 'light' : 'dark';

/** Calls changed whenever the system's theme changes, until the returned function is called. */
export function watchSystemTheme(changed: () => void): () => void {
    const query = systemLight();
    query?.addEventListener('change', changed);
    return () => query?.removeEventListener('change', changed);
}

/**
 * Reads the saved choice and puts its theme on the page. It runs before the
 * window is drawn, so that nobody sees the other theme flash by.
 */
export async function loadTheme(): Promise<void> {
    try {
        const choice = await GetTheme();
        saved = themeChoices.find(c => c.value === choice)?.value ?? 'dark';
        document.documentElement.dataset.theme = saved === 'system' ? systemTheme() : saved;
    } catch (e) {
        console.error('[theme] failed to read the saved theme:', e);
    }
}
