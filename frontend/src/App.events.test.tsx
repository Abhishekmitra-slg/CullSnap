import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../wailsjs/go/app/App';
import App from './App';
import { emit, reset } from './hooks/fakeRuntime';

vi.mock('../wailsjs/go/app/App');
vi.mock('../wailsjs/runtime/runtime', () => import('./hooks/fakeRuntime'));

beforeEach(() => {
    // jsdom has no layout, so it lacks ResizeObserver.
    vi.stubGlobal('ResizeObserver', class {
        observe() {}
        unobserve() {}
        disconnect() {}
    });
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockResolvedValue(undefined);
    vi.mocked(backend.GetAppConfig).mockResolvedValue({ probe: { OS: 'darwin' } } as never);
    vi.mocked(backend.GetAboutInfo).mockResolvedValue({ version: '1.0.0', contributors: [] } as never);
});

afterEach(() => {
    cleanup();
    reset();
    vi.unstubAllGlobals();
});

const send = (event: string, data?: unknown) => act(() => emit(event, data));
const update = { version: '9.0.0', releaseURL: '', homebrew: false };

describe('a closed dialog', () => {
    it('leaves the "device connected" message working', async () => {
        const user = userEvent.setup();
        render(<App />);
        await user.click(await screen.findByRole('button', { name: 'Add photos' }));
        await user.click(await screen.findByRole('menuitem', { name: 'Device…' }));
        fireEvent.click(screen.getByRole('dialog', { name: 'Import from device' }).parentElement!);
        expect(screen.queryByRole('dialog')).toBeNull();

        send('device-connected', { name: 'Test Phone', serial: '1' });

        expect(screen.getByText('Test Phone connected')).toBeTruthy();
    });

    it('leaves the update message working after "Check for updates"', async () => {
        const user = userEvent.setup();
        render(<App />);
        await user.click(screen.getByRole('button', { name: /about/i }));
        await user.click(await screen.findByRole('button', { name: /check for updates/i }));
        send('update:available', update);
        fireEvent.click(screen.getByRole('dialog', { name: 'About CullSnap' }).parentElement!);

        send('update:error', { message: 'download failed' });

        expect(screen.getByText('download failed')).toBeTruthy();
    });

    it('shows an update that is found while About is open', async () => {
        const user = userEvent.setup();
        render(<App />);
        await user.click(screen.getByRole('button', { name: /about/i }));
        await user.click(await screen.findByRole('button', { name: /check for updates/i }));

        send('update:available', update);

        expect(screen.getByText('Update Available')).toBeTruthy();
    });
});
