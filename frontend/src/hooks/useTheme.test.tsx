import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime');

let systemLight = false;
const watchers = new Set<() => void>();
const changeSystem = (light: boolean) => act(() => {
    systemLight = light;
    watchers.forEach(changed => changed());
});

beforeEach(() => {
    // The choice that was read is kept for as long as the page lives.
    vi.resetModules();
    vi.clearAllMocks();
    systemLight = false;
    watchers.clear();
    delete document.documentElement.dataset.theme;
    vi.stubGlobal('matchMedia', () => ({
        get matches() { return systemLight; },
        addEventListener: (_: string, changed: () => void) => watchers.add(changed),
        removeEventListener: (_: string, changed: () => void) => watchers.delete(changed),
    }));
});
afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});

// A start of the app with this saved choice.
async function start(saved: string | Error) {
    const theme = await import('../theme');
    const { useTheme } = await import('./useTheme');
    const app = await import('../../wailsjs/go/app/App');
    if (saved instanceof Error) vi.mocked(app.GetTheme).mockRejectedValue(saved);
    else vi.mocked(app.GetTheme).mockResolvedValue(saved);
    await theme.loadTheme();
    const beforeDrawing = document.documentElement.dataset.theme;
    return { beforeDrawing, app, ...renderHook(() => useTheme()) };
}
const shown = () => document.documentElement.dataset.theme;

describe('useTheme', () => {
    it.each([
        ['', 'dark'],
        ['dark', 'dark'],
        ['light', 'light'],
        ['system', 'light'],
    ])('starts with the saved choice %o, before the window is drawn', async (saved, expected) => {
        systemLight = true;
        const { beforeDrawing } = await start(saved);

        expect(beforeDrawing).toBe(expected);
        expect(shown()).toBe(expected);
    });

    it('saves a new choice with what it shows', async () => {
        const { result, app } = await start('dark');
        act(() => result.current.setChoice('light'));

        expect(shown()).toBe('light');
        expect(app.SaveTheme).toHaveBeenLastCalledWith('light', 'light');
    });

    it('follows the system while the app runs, only when asked to', async () => {
        const { result, app } = await start('system');
        changeSystem(true);
        expect(shown()).toBe('light');
        expect(app.SaveTheme).toHaveBeenLastCalledWith('system', 'light');

        act(() => result.current.setChoice('dark'));
        changeSystem(false);
        changeSystem(true);

        expect(shown()).toBe('dark');
    });

    it('does not overwrite a choice that it could not read', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        const { result, app } = await start(new Error('database is locked'));
        expect(shown()).toBe('dark');
        expect(app.SaveTheme).not.toHaveBeenCalled();

        act(() => result.current.setChoice('light'));
        expect(app.SaveTheme).toHaveBeenLastCalledWith('light', 'light');
    });
});

it('colours the title bar to match', async () => {
    const { result } = await start('dark');
    const window = await import('../../wailsjs/runtime/runtime');

    act(() => result.current.setChoice('system'));

    expect(window.WindowSetSystemDefaultTheme).toHaveBeenCalled();
});
