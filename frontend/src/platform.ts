// The one place that knows how each system writes its keys.

/** Whether this is a Mac, where the Command key takes the place of Control. */
export function isMac(): boolean {
    return navigator.userAgent.includes('Mac');
}

const arrows: Record<string, string> = {arrowleft: '←', arrowright: '→', arrowup: '↑', arrowdown: '↓'};
const macKeys: Record<string, string> = {...arrows, mod: '⌘', shift: '⇧', alt: '⌥', enter: '↩', escape: 'Esc'};
const otherKeys: Record<string, string> = {...arrows, mod: 'Ctrl', shift: 'Shift', alt: 'Alt', enter: 'Enter', escape: 'Esc'};

/** The same shortcut as aria-keyshortcuts writes it, such as "Meta+K" or "Control+K". */
export function ariaShortcut(keys: string): string {
    const names: Record<string, string> = {mod: isMac() ? 'Meta' : 'Control', shift: 'Shift', alt: 'Alt', enter: 'Enter', escape: 'Escape'};
    return keys.split('+').map(key => names[key] ?? key).join('+');
}

/** Writes a shortcut such as "mod+k" as this system does: ⌘K or Ctrl+K. */
export function shortcutLabel(keys: string): string {
    const names = isMac() ? macKeys : otherKeys;
    return keys.split('+')
        .map(key => names[key] ?? (key.length === 1 || /^f\d+$/.test(key) ? key.toUpperCase() : key))
        .join(isMac() ? '' : '+');
}
