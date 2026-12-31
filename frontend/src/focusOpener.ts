// WebKit, which the Mac app runs in, does not focus a button that is clicked. What
// is opened with the mouse would then give the focus back to nothing when it
// closes, so the last thing that was clicked is remembered.
let clicked: Element | null = null;

document.addEventListener('pointerdown', event => {
    clicked = event.target instanceof Element ? event.target.closest('button, input, select, textarea, [tabindex]') : null;
}, true);
// From the keyboard, the focus itself says where the person is.
document.addEventListener('keydown', () => { clicked = null; }, true);

/**
 * The button that was clicked, if the click left the focus on nothing. null where
 * the focus itself says where the person is, which is then left to decide.
 */
export function clickedWithoutFocus(): HTMLElement | null {
    if (!(clicked instanceof HTMLElement) || !clicked.isConnected) return null;
    // WebKit puts the focus on what the button is in, if that takes it, or on nothing.
    const focused = document.activeElement;
    return focused && focused !== clicked && focused.contains(clicked) ? clicked : null;
}
