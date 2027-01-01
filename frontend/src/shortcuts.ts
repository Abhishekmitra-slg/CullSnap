// Inputs that do not take typed text. A click leaves the focus on them, and the culling
// keys should keep working there.
const NON_TEXT_INPUTS = new Set(['button', 'checkbox', 'color', 'file', 'image', 'radio', 'range', 'reset', 'submit']);

// Inputs that the arrow keys change.
const ARROW_KEY_INPUTS = new Set(['radio', 'range']);

/** Whether typed text goes into the element, so that undo there means undoing typing. */
export function isTextField(element: EventTarget | null): boolean {
    if (element instanceof HTMLInputElement) return !NON_TEXT_INPUTS.has(element.type);
    return element instanceof HTMLTextAreaElement
        || (element instanceof HTMLElement && Boolean(element.isContentEditable));
}

/**
 * Whether an Escape belongs to a small panel that is open, such as token use. Such a panel
 * is the topmost layer but not a dialog, so what lies under it must ask before it closes.
 */
export const isPanelEscape = (event: KeyboardEvent) =>
    event.key === 'Escape' && document.querySelector('[data-popover]') !== null;

// Whether a menu, a dialog (unless overDialogs) or a view over the photos (unless overPages) is open.
export function isCovered(overPages = false, overDialogs = false): boolean {
    if (document.querySelector(overDialogs ? '[role="menu"]' : '[aria-modal="true"], [role="menu"]')) return true;
    return !overPages && document.querySelector('[data-takes-keys]') !== null;
}

// isShortcutBlocked reports whether a key press belongs to something other than the photo
// shortcuts (S, A, 1 to 5 and the arrows).
//
// Open dialogs and menus are found in the page instead of through React state, because
// some of them are held by child components. Every dialog therefore has to set
// aria-modal="true". A menu is found by its role: it takes letters and arrows, and the
// zoom keys are read before the menu would see them. A view that covers the photos, such
// as the settings, is marked data-takes-keys.
export function isShortcutBlocked(event: KeyboardEvent, { withModifier = false, overPages = false, fromText = false, overDialogs = false } = {}): boolean {
    // Combinations such as Cmd+A or Ctrl+1 belong to the system or the webview.
    // A shortcut that has a modifier itself says so.
    if (!withModifier && (event.metaKey || event.ctrlKey || event.altKey)) return true;
    if (isPanelEscape(event) || isCovered(overPages, overDialogs)) return true;

    if (fromText) return false;

    const target = event.target;
    // In a row of tabs the arrows move from tab to tab.
    if (event.key.startsWith('Arrow') && target instanceof Element && target.closest('[role="tablist"]')) return true;
    if (target instanceof HTMLInputElement) {
        if (!NON_TEXT_INPUTS.has(target.type)) return true;
        return ARROW_KEY_INPUTS.has(target.type) && event.key.startsWith('Arrow');
    }
    return target instanceof HTMLTextAreaElement
        || target instanceof HTMLSelectElement
        || (target instanceof HTMLElement && Boolean(target.isContentEditable));
}
