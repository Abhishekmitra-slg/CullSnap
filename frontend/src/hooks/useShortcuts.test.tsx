import { cleanup, fireEvent, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useShortcuts, type ShortcutActions } from './useShortcuts';

afterEach(cleanup);

const actions = (): ShortcutActions =>
    ({
        openCommandBox: vi.fn(), openShortcuts: vi.fn(), openGuide: vi.fn(), undo: vi.fn(), redo: vi.fn(), toggleAIPanel: vi.fn(), togglePick: vi.fn(), reject: vi.fn(), unflag: vi.fn(), rate: vi.fn(), clearRating: vi.fn(), move: vi.fn(),
        extend: vi.fn(), selectAll: vi.fn(), resizeCells: vi.fn(), collapseSelection: vi.fn(),
        togglePanels: vi.fn(), compare: vi.fn(), showGrid: vi.fn(), showCull: vi.fn(), open: vi.fn(), back: vi.fn(),
        pickAndNext: vi.fn(), rejectAndNext: vi.fn(), rateAndNext: vi.fn(),
    });

it('rates without moving on where Shift types the digit', () => {
    const calls = actions();
    renderHook(() => useShortcuts(calls));
    fireEvent.keyDown(window, { key: '3', code: 'Digit3', shiftKey: true });
    expect(calls.rate).toHaveBeenCalledWith(3);
    expect(calls.rateAndNext).not.toHaveBeenCalled();
});

it.each(['p', 'x', 'u', '0', '4'])('marks once for %s held down', key => {
    const calls = actions();
    renderHook(() => useShortcuts(calls));
    fireEvent.keyDown(window, { key, repeat: true });
    for (const call of Object.values(calls)) expect(call).not.toHaveBeenCalled();
});

it('selects all photos when the menu selects the page, not when the pointer does', () => {
    const calls = actions();
    renderHook(() => useShortcuts(calls));
    fireEvent.pointerDown(document.body);
    fireEvent(document.body, new Event('selectstart', { bubbles: true, cancelable: true }));
    fireEvent.pointerUp(document.body);
    expect(calls.selectAll).not.toHaveBeenCalled();
    const taken = !fireEvent(document.body, new Event('selectstart', { bubbles: true, cancelable: true }));
    expect(taken).toBe(true);
    expect(calls.selectAll).toHaveBeenCalledOnce();
});

it.each<[string, KeyboardEventInit, keyof ShortcutActions, unknown[]]>([
    ['z', { metaKey: true }, 'undo', []],
    ['k', { metaKey: true }, 'openCommandBox', []],
    ['?', { shiftKey: true }, 'openShortcuts', []],
    ['F1', {}, 'openGuide', []],
    ['Z', { metaKey: true, shiftKey: true }, 'redo', []],
    ['y', { ctrlKey: true }, 'redo', []],
    ['a', {}, 'toggleAIPanel', []],
    ['S', {}, 'togglePick', []],
    ['5', {}, 'rate', [5]],
    ['ArrowUp', {}, 'move', ['ArrowUp']],
    ['I', {}, 'toggleAIPanel', []],
    ['p', {}, 'togglePick', []],
    ['0', {}, 'clearRating', []],
    ['x', {}, 'reject', []],
    ['U', {}, 'unflag', []],
    ['P', { shiftKey: true }, 'pickAndNext', []],
    ['X', { shiftKey: true }, 'rejectAndNext', []],
    ['#', { shiftKey: true, code: 'Digit3' }, 'rateAndNext', [3]],
    ['h', {}, 'togglePanels', []],
    ['c', {}, 'compare', []],
    ['g', {}, 'showGrid', []],
    ['e', {}, 'showCull', []],
    ['Enter', {}, 'open', []],
    ['Escape', {}, 'back', []],
    ['ArrowDown', { shiftKey: true }, 'extend', ['ArrowDown']],
    ['a', { metaKey: true }, 'selectAll', []],
    ['d', { ctrlKey: true }, 'collapseSelection', []],
    ['=', { metaKey: true }, 'resizeCells', [1]],
    ['-', { ctrlKey: true }, 'resizeCells', [-1]],
])('runs the action of %s', (key, init, action, args) => {
    const given = actions();
    renderHook(() => useShortcuts(given));
    fireEvent.keyDown(window, { key, ...init });

    expect(given[action]).toHaveBeenCalledExactlyOnceWith(...args);
});

it.each([[',', 'metaKey'], ['i', 'ctrlKey'], ['b', 'metaKey']] as const)('leaves %s with %s to the menu', (key, modifier) => {
    const given = actions();
    renderHook(() => useShortcuts(given));
    fireEvent.keyDown(window, { key, [modifier]: true });

    Object.values(given).forEach(action => expect(action).not.toHaveBeenCalled());
});

it('stops listening when the screen goes away', () => {
    const given = actions();
    renderHook(() => useShortcuts(given)).unmount();
    fireEvent.keyDown(window, { key: 's' });

    expect(given.togglePick).not.toHaveBeenCalled();
});

it('leaves Enter to the button that has the focus', () => {
    const given = actions();
    renderHook(() => useShortcuts(given));
    const button = document.body.appendChild(document.createElement('button'));
    fireEvent.keyDown(button, { key: 'Enter' });
    button.remove();

    expect(given.open).not.toHaveBeenCalled();
});

it('opens only the command box and the key list over a page that takes the keys', () => {
    const given = actions();
    renderHook(() => useShortcuts(given));
    const page = document.body.appendChild(document.createElement('div'));
    page.setAttribute('data-takes-keys', '');
    fireEvent.keyDown(window, { key: 'p' });
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    fireEvent.keyDown(window, { key: '?', shiftKey: true });
    page.remove();

    expect(given.togglePick).not.toHaveBeenCalled();
    expect(given.openCommandBox).toHaveBeenCalled();
    expect(given.openShortcuts).toHaveBeenCalled();
});

it('keeps a held Command+A from the web view', () => {
    const given = actions();
    renderHook(() => useShortcuts(given));
    const unhandled = fireEvent.keyDown(window, { key: 'a', metaKey: true, repeat: true });

    expect(unhandled).toBe(false);
    expect(given.selectAll).not.toHaveBeenCalled();
});

it.each<[string, string, KeyboardEventInit, number]>([
    ['Control+K elsewhere', 'Linux', { ctrlKey: true }, 1],
    ['Command+K on a Mac', 'Macintosh', { metaKey: true }, 1],
    // There it deletes to the end of the line.
    ['Control+K on a Mac', 'Macintosh', { ctrlKey: true }, 0],
])('opens the command box from a text box with %s', (_, agent, init, times) => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(agent);
    const given = actions();
    renderHook(() => useShortcuts(given));
    const box = document.body.appendChild(document.createElement('input'));
    fireEvent.keyDown(box, { key: 'k', ...init });
    box.remove();
    vi.restoreAllMocks();

    expect(given.openCommandBox).toHaveBeenCalledTimes(times);
});
