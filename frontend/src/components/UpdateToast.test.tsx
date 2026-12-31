import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DownloadUpdate } from '../../wailsjs/go/app/App';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { emit, reset } from '../hooks/fakeRuntime';
import { ToastRegion } from '../ui/Toast/ToastRegion';
import { UpdateToast } from './UpdateToast';

vi.mock('../../wailsjs/runtime/runtime', async () => {
    const fake = await import('../hooks/fakeRuntime');
    return { ...fake, ClipboardSetText: vi.fn(() => Promise.resolve(true)) };
});
vi.mock('../../wailsjs/go/app/App', () => ({
    DownloadUpdate: vi.fn(() => Promise.resolve()),
    RestartForUpdate: vi.fn(() => Promise.resolve()),
}));

afterEach(() => {
    cleanup();
    reset();
});

const announce = (homebrew: boolean) => {
    render(<><UpdateToast /><ToastRegion /></>);
    act(() => emit('update:available', { version: '9.0.0', releaseURL: '', homebrew }));
};

describe('UpdateToast', () => {
    it('gives a Homebrew install the upgrade command and no download', async () => {
        announce(true);
        expect(await screen.findByText('brew update && brew upgrade --cask cullsnap')).toBeTruthy();
        expect(screen.queryByRole('button', { name: /download/i })).toBeNull();

        await userEvent.click(screen.getByRole('button', { name: 'Copy command' }));
        expect(ClipboardSetText).toHaveBeenCalledWith('brew update && brew upgrade --cask cullsnap');
    });

    it('offers other installs a download', async () => {
        announce(false);
        await userEvent.click(await screen.findByRole('button', { name: /download/i }));
        expect(DownloadUpdate).toHaveBeenCalled();
        expect(screen.queryByText(/brew/)).toBeNull();
    });
});
