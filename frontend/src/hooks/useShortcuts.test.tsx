import { cleanup, fireEvent, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useShortcuts, type ShortcutActions } from './useShortcuts';

afterEach(cleanup);

const actions = (): ShortcutActions =>
    ({ openSettings: vi.fn(), toggleAIPanel: vi.fn(), togglePick: vi.fn(), rate: vi.fn(), move: vi.fn() });

it.each<[string, KeyboardEventInit, keyof ShortcutActions, unknown[]]>([
    [',', { metaKey: true }, 'openSettings', []],
    ['i', { ctrlKey: true }, 'toggleAIPanel', []],
    ['a', {}, 'toggleAIPanel', []],
    ['S', {}, 'togglePick', []],
    ['5', {}, 'rate', [5]],
    ['ArrowUp', {}, 'move', ['ArrowUp']],
])('runs the action of %s', (key, init, action, args) => {
    const given = actions();
    renderHook(() => useShortcuts(given));
    fireEvent.keyDown(window, { key, ...init });

    expect(given[action]).toHaveBeenCalledExactlyOnceWith(...args);
});

it('stops listening when the screen goes away', () => {
    const given = actions();
    renderHook(() => useShortcuts(given)).unmount();
    fireEvent.keyDown(window, { key: 's' });

    expect(given.togglePick).not.toHaveBeenCalled();
});
