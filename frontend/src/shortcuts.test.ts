import { afterEach, describe, expect, it } from 'vitest';
import { isShortcutBlocked } from './shortcuts';

afterEach(() => { document.body.innerHTML = ''; });

// pressOn returns what the shortcut handler on window would decide for a key press
// made while the given element has the focus.
function pressOn(html: string, init: KeyboardEventInit = { key: 's' }): boolean {
    document.body.innerHTML = html;
    const target = document.body.querySelector('[data-target]') ?? document.body;
    let blocked: boolean | undefined;
    const listener = (e: KeyboardEvent) => { blocked = isShortcutBlocked(e); };
    window.addEventListener('keydown', listener);
    target.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, ...init }));
    window.removeEventListener('keydown', listener);
    return blocked!;
}

describe('isShortcutBlocked', () => {
    it.each([
        ['the page', '', 's', false],
        ['a button', '<button data-target>x</button>', '1', false],
        ['a checkbox', '<input type="checkbox" data-target>', 's', false],
        ['a slider and a rating key', '<input type="range" data-target>', '3', false],
        ['a slider and an arrow key', '<input type="range" data-target>', 'ArrowLeft', true],
        ['a radio button and an arrow key', '<input type="radio" data-target>', 'ArrowDown', true],
        ['a text box', '<input type="text" data-target>', 's', true],
        ['a text box without a type', '<input data-target>', '1', true],
        ['a number box', '<input type="number" data-target>', 'ArrowUp', true],
        ['a text area', '<textarea data-target></textarea>', 'a', true],
        ['a list box', '<select data-target></select>', 'ArrowDown', true],
        ['the page behind an open dialog', '<div role="dialog" aria-modal="true"></div>', 's', true],
        ['the page behind an open menu', '<div role="menu"></div>', 'ArrowLeft', true],
    ])('on %s', (_name, html, key, want) => {
        expect(pressOn(html, { key })).toBe(want);
    });

    it.each(['metaKey', 'ctrlKey', 'altKey'])('leaves combinations with %s alone', modifier => {
        expect(pressOn('', { key: 'a', [modifier]: true })).toBe(true);
    });

    it('allows Shift, which types the upper case shortcut letters', () => {
        expect(pressOn('', { key: 'S', shiftKey: true })).toBe(false);
    });

    it('blocks editable content', () => {
        const editable = document.createElement('div');
        // jsdom does not implement isContentEditable.
        Object.defineProperty(editable, 'isContentEditable', { value: true });
        const event = new KeyboardEvent('keydown', { key: 's' });
        Object.defineProperty(event, 'target', { value: editable });
        expect(isShortcutBlocked(event)).toBe(true);
    });
});
