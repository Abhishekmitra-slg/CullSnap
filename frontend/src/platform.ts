// The one place that knows how each system writes its keys.

/** Whether this is a Mac, where the Command key takes the place of Control. */
export function isMac(): boolean {
    return navigator.userAgent.includes('Mac');
}

const macKeys: Record<string, string> = {mod: '⌘', shift: '⇧', alt: '⌥', enter: '↩', escape: 'Esc'};
const otherKeys: Record<string, string> = {mod: 'Ctrl', shift: 'Shift', alt: 'Alt', enter: 'Enter', escape: 'Esc'};

/** Writes a shortcut such as "mod+k" as this system does: ⌘K or Ctrl+K. */
export function shortcutLabel(keys: string): string {
    const names = isMac() ? macKeys : otherKeys;
    return keys.split('+')
        .map(key => names[key] ?? (key.length === 1 ? key.toUpperCase() : key))
        .join(isMac() ? '' : '+');
}
