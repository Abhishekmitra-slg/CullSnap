import { expectFocusReturn } from '../focusReturn.testing';
import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CancelImportsMove, DismissImportsMoveNotice, GetImportsMove, MoveImports } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { ImportsMoveModal } from './ImportsMoveModal';

vi.mock('../../wailsjs/go/app/App', () => ({
    CancelImportsMove: vi.fn(),
    DismissImportsMoveNotice: vi.fn(),
    GetImportsMove: vi.fn(),
    MoveImports: vi.fn(),
}));
vi.mock('../../wailsjs/runtime/runtime', () => ({ EventsOn: vi.fn() }));

afterEach(cleanup);

const status = (overrides: Record<string, unknown> = {}) => app.ImportsMoveStatus.createFrom({
    moved: [], pendingPhotos: 0, pendingBytes: 0, targetDir: '/pictures/CullSnap Imports', problems: [], running: false,
    ...overrides,
});
const pending = (overrides: Record<string, unknown> = {}) => status({ pendingPhotos: 3, pendingBytes: 2048, ...overrides });

describe('ImportsMoveModal', () => {
    const handlers = new Map<string, (data?: unknown) => void>();
    const emit = (name: string, data?: unknown) => act(() => { handlers.get(name)?.(data); });
    const onShowFolder = vi.fn();
    const onMoved = vi.fn();
    const show = () => render(<ImportsMoveModal onShowFolder={onShowFolder} onMoved={onMoved} />);

    beforeEach(() => {
        handlers.clear();
        onShowFolder.mockReset();
        onMoved.mockReset();
        vi.mocked(EventsOn).mockImplementation((name, callback) => {
            handlers.set(name, callback);
            return () => handlers.delete(name);
        });
        vi.mocked(CancelImportsMove).mockResolvedValue();
        vi.mocked(DismissImportsMoveNotice).mockResolvedValue();
    });

    it('shows nothing when there is nothing to say, and asks again when the app is ready', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(status());
        show();
        await act(async () => {});
        expect(screen.queryByRole('dialog')).toBeNull();

        vi.mocked(GetImportsMove).mockResolvedValue(pending());
        await emit('app-ready');
        expect(screen.getByRole('dialog')).toBeTruthy();
    });

    it('tells once where the photos are now', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(status({ moved: [{ from: '/cache/a', to: '/pictures/a' }] }));
        show();
        expect(await screen.findByText('Your imported photos are now in /pictures/CullSnap Imports, with their ratings and selections.')).toBeTruthy();
        await userEvent.click(screen.getByRole('button', { name: 'Show in folder' }));
        expect(onShowFolder).toHaveBeenCalledWith('/pictures/CullSnap Imports');
        await userEvent.click(screen.getByRole('button', { name: 'OK' }));
        expect(DismissImportsMoveNotice).toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('says before it moves that a sync service will upload the photos', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(pending({ syncProvider: 'OneDrive' }));
        show();
        expect(await screen.findByText(/syncs to OneDrive, which will upload the photos/)).toBeTruthy();
    });

    it('asks before it moves and can be put off', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(pending());
        show();
        expect((await screen.findByRole('dialog')).textContent).toContain(
            '3 photos (2.0 KB) from earlier imports are still in a cache folder that the system may empty. Move them to /pictures/CullSnap Imports?');
        await userEvent.click(screen.getByRole('button', { name: 'Later' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(MoveImports).not.toHaveBeenCalled();
    });

    it('shows progress with only a way to cancel, then what was moved', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(pending());
        let finish = () => {};
        vi.mocked(MoveImports).mockReturnValue(new Promise<void>(resolve => { finish = resolve; }));
        show();
        await userEvent.click(await screen.findByRole('button', { name: 'Move now' }));

        await emit('imports-move-progress', { done: 1, total: 4 });
        expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('25');
        expect(screen.getAllByRole('button').map(b => b.textContent)).toEqual(['Cancel']);
        await userEvent.keyboard('{Escape}');
        expect(screen.getByRole('dialog')).toBeTruthy();
        await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
        expect(CancelImportsMove).toHaveBeenCalled();

        const moved = [{ from: '/cache/a', to: '/pictures/a' }];
        vi.mocked(GetImportsMove).mockResolvedValue(status({ moved }));
        await emit('imports-moved', { moved });
        await act(async () => { finish(); });
        expect(onMoved).toHaveBeenCalledWith(moved);
        expect(screen.getByRole('button', { name: 'OK' })).toBeTruthy();
    });

    it('shows problems as an alert', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(pending({ problems: ['Not enough space.'] }));
        vi.mocked(MoveImports).mockRejectedValue('CullSnap is busy.');
        show();
        expect((await screen.findByRole('alert')).textContent).toBe('Not enough space.');
        await userEvent.click(screen.getByRole('button', { name: 'Move now' }));
        expect((await screen.findByRole('alert')).textContent).toBe('CullSnap is busy.Not enough space.');
    });

    it('shows problems when nothing is left to move', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(status({ problems: ['A file was left.'] }));
        show();
        expect((await screen.findByRole('alert')).textContent).toBe('A file was left.');
        await userEvent.click(screen.getByRole('button', { name: 'Close' }));
        expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('gives the focus back when it is put off', async () => {
        vi.mocked(GetImportsMove).mockResolvedValue(pending());
        await expectFocusReturn(() => <ImportsMoveModal onShowFolder={onShowFolder} onMoved={onMoved} />, 'Later');
    });
});
