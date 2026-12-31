import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { newChoice } from '../hooks/latestChoice';
import { CHECK_LIMIT_MS } from './useRecentShoots';
import { Welcome } from './Welcome';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime');
vi.mock('../mediaURL', () => ({ mediaURL: (path: string) => `media:${path}` }));

const shoot = (path: string, photos = 212, cover = '/cache/a.jpg') =>
    app.RecentShoot.createFrom({ path, photos, date: '2026-05-03T12:00:00Z', cover });

beforeEach(() => {
    vi.mocked(backend.GetRecentShoots).mockResolvedValue([shoot('/shoots/Harbour'), shoot('/shoots/Studio', 1, '')]);
    vi.mocked(backend.FolderExists).mockResolvedValue(true);
    vi.mocked(backend.RemoveRecentFolder).mockResolvedValue(undefined);
});

afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.resetAllMocks();
});

function show(props: Partial<React.ComponentProps<typeof Welcome>> = {}) {
    const actions = {
        onOpenDir: vi.fn(), onChooseFolder: vi.fn(), onOpenCloud: vi.fn(), onOpenDevice: vi.fn(), ...props,
    };
    const view = render(<Welcome {...actions} />);
    return { ...view, actions };
}

const card = (name: RegExp) => screen.findByRole('button', { name });

describe('Welcome', () => {
    it('describes each recent shoot with what is known', async () => {
        vi.mocked(backend.GetRecentShoots).mockResolvedValue([
            shoot('/shoots/Harbour'),
            app.RecentShoot.createFrom({ path: '/shoots/Old', photos: -1, date: '', cover: '' }),
        ]);
        const { container } = show();

        expect((await card(/Harbour/)).textContent).toMatch(/212 photos · .*2026/);
        expect((await card(/Old/)).textContent).toBe('Old');
        expect(container.querySelector('img')?.getAttribute('src')).toBe('media:/cache/a.jpg');
    });

    it('offers the three ways to add photos, without a device where none can be read', async () => {
        const { actions } = show({ onOpenDevice: undefined });

        fireEvent.click(screen.getByRole('button', { name: 'Open Folder' }));
        fireEvent.click(screen.getByRole('button', { name: 'From the cloud' }));

        expect(actions.onChooseFolder).toHaveBeenCalledOnce();
        expect(actions.onOpenCloud).toHaveBeenCalledOnce();
        expect(screen.queryByRole('button', { name: 'From a camera or phone' })).toBeNull();
    });

    it('opens a folder that is there', async () => {
        const { actions } = show();

        fireEvent.click(await card(/Harbour/));

        await waitFor(() => expect(actions.onOpenDir).toHaveBeenCalledWith('/shoots/Harbour'));
    });

    it.each([
        ['another card', () => fireEvent.click(screen.getByRole('button', { name: /Studio/ }))],
        ['another choice elsewhere', () => { newChoice(); }],
        ['leaving the view', () => cleanup()],
    ])('drops a card whose drive answers late, after %s', async (_name, newer) => {
        const { actions } = show();
        await card(/Harbour/);
        await act(async () => {});
        let answer: (exists: boolean) => void = () => {};
        vi.mocked(backend.FolderExists).mockImplementationOnce(() => new Promise(resolve => { answer = resolve; }) as never);

        fireEvent.click(screen.getByRole('button', { name: /Harbour/ }));
        newer();
        await act(async () => answer(true));

        expect(actions.onOpenDir).not.toHaveBeenCalledWith('/shoots/Harbour');
    });

    it('does not open a folder that is gone, and offers to take it off the list', async () => {
        vi.mocked(backend.FolderExists).mockImplementation(dir => Promise.resolve(dir !== '/shoots/Harbour'));
        const { actions } = show();

        fireEvent.click(await card(/Harbour/));
        await screen.findByText(/Not found/);
        expect(actions.onOpenDir).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole('button', { name: 'Remove from list' }));
        expect(backend.RemoveRecentFolder).toHaveBeenCalledWith('/shoots/Harbour');
    });

    it('shows every shoot while a drive does not answer', async () => {
        vi.useFakeTimers();
        vi.mocked(backend.FolderExists).mockImplementation(dir =>
            dir === '/shoots/Harbour' ? new Promise(() => {}) as ReturnType<typeof backend.FolderExists> : Promise.resolve(true));
        show();
        await act(() => vi.advanceTimersByTimeAsync(0));

        expect(screen.getByRole('button', { name: /Harbour/ })).toBeTruthy();
        expect(screen.getByRole('button', { name: /Studio/ })).toBeTruthy();
        expect(screen.queryByText(/not answering/)).toBeNull();

        await act(() => vi.advanceTimersByTimeAsync(CHECK_LIMIT_MS));
        expect(screen.getByText('Its drive is not answering.')).toBeTruthy();
    });
});
