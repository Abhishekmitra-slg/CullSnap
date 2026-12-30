import { render, screen, act, cleanup } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { UpdateToast } from './UpdateToast';

const handlers = new Map<string, (data: unknown) => void>();

vi.mock('../../wailsjs/runtime/runtime', () => ({
    EventsOn: (name: string, handler: (data: unknown) => void) => { handlers.set(name, handler); },
    EventsOff: (name: string) => { handlers.delete(name); },
}));
vi.mock('../../wailsjs/go/app/App', () => ({
    DownloadUpdate: vi.fn(),
    RestartForUpdate: vi.fn(),
}));

const announce = (homebrew: boolean) => act(() => {
    handlers.get('update:available')?.({ version: '9.0.0', releaseURL: '', homebrew });
});

describe('UpdateToast', () => {
    beforeEach(() => handlers.clear());
    afterEach(cleanup);

    it('gives a Homebrew install the upgrade command and no download', () => {
        render(<UpdateToast />);
        announce(true);
        expect(screen.getByText('brew update && brew upgrade --cask cullsnap')).toBeTruthy();
        expect(screen.queryByRole('button', { name: /download/i })).toBeNull();
    });

    it('offers other installs a download', () => {
        render(<UpdateToast />);
        announce(false);
        expect(screen.getByRole('button', { name: /download/i })).toBeTruthy();
        expect(screen.queryByText(/brew/)).toBeNull();
    });
});
