import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {RecentShoot} from '../backend';
import {app} from '../../wailsjs/go/models';
import { CommandBox, type CommandBoxProps } from './CommandBox';

vi.mock('../../wailsjs/go/app/App');

beforeEach(() => {
    Element.prototype.scrollIntoView = () => {};
    vi.mocked(backend.GetAgents).mockRejectedValue(new Error('assistants are off'));
    vi.mocked(backend.GetConnections).mockRejectedValue(new Error('connecting is off'));
    vi.mocked(backend.GetRecentShoots).mockResolvedValue(
        [RecentShoot.createFrom({ path: '/shoots/wedding', photos: 3, date: '', cover: '' })]);
});

afterEach(() => {
    cleanup();
    vi.resetAllMocks();
});

async function open(props: Partial<CommandBoxProps> = {}) {
    const given: CommandBoxProps = {
        has: { folder: true, photo: true, undo: false, redo: false },
        run: { 'photo.pick': vi.fn(), 'edit.undo': vi.fn() },
        more: [{ id: 'rejects', title: 'Move 2 rejects…', run: vi.fn() }],
        people: [{ id: 7, label: 'Priya' }], onPerson: vi.fn(),
        files: [{ path: '/p/IMG_0042.CR3', name: 'IMG_0042.CR3' }], onFile: vi.fn(),
        mac: false, onSetting: vi.fn(), onFolder: vi.fn(), onGuide: vi.fn(), onClose: vi.fn(),
        ...props,
    };
    const user = userEvent.setup();
    render(<CommandBox {...given} />);
    const input = await screen.findByRole('combobox', { name: /search commands/i });
    await waitFor(() => expect(document.activeElement).toBe(input));
    const listed = () => screen.queryAllByRole('option').map(o => o.textContent);
    return { user, input, given, listed };
}

describe('CommandBox', () => {
    it('is modal and lists the commands that can run', async () => {
        const { listed } = await open();

        expect(screen.getByRole('dialog').getAttribute('aria-modal')).toBe('true');
        // Nothing to undo, so Undo is not offered.
        expect(listed()).toEqual(['PickP', 'Move 2 rejects…']);
    });

    it.each<[string, keyof CommandBoxProps, unknown[]]>([
        ['priya', 'onPerson', [7]],
        ['0042', 'onFile', ['/p/IMG_0042.CR3']],
        ['wedding', 'onFolder', ['/shoots/wedding']],
        ['theme dark', 'onSetting', ['appearance', 'Theme']],
        ['trim', 'onGuide', ['video']],
    ])('finds %s and takes it with Enter', async (typed, called, args) => {
        const { user, given } = await open();
        await user.keyboard(typed);
        await waitFor(() => expect(screen.getAllByRole('option')).toHaveLength(1));
        await user.keyboard('{Enter}');

        expect(given.onClose).toHaveBeenCalled();
        await waitFor(() => expect(given[called]).toHaveBeenCalledExactlyOnceWith(...args));
    });

    it('runs the marked line, which the arrows move', async () => {
        const { user, given } = await open();
        await user.keyboard('{ArrowDown}{Enter}');

        await waitFor(() => expect(given.more[0].run).toHaveBeenCalled());
        expect(given.run['photo.pick']).not.toHaveBeenCalled();
    });

    it.each([[false, 0], [true, 1]])('lists a setting that only a Mac has when mac is %s', async (mac, count) => {
        const { user } = await open({ mac });
        await user.keyboard('heic decoder');

        expect(screen.queryAllByRole('option')).toHaveLength(count);
    });

    it('leads to the assistants only where the backend has them', async () => {
        const off = await open();
        await off.user.type(off.input, 'codex');
        expect(screen.queryByRole('option', {name: /^Assistants/})).toBeNull();
        cleanup();
        vi.mocked(backend.GetAgents).mockResolvedValue([]);
        const on = await open();
        await on.user.type(on.input, 'codex');
        expect(await screen.findByRole('option', {name: /^Assistants/})).toBeTruthy();
    });

    it('leads to the connected programs only where the backend lets them connect', async () => {
        const off = await open();
        await off.user.type(off.input, 'cullsnap');
        expect(screen.queryByRole('option', {name: /^Connected programs/})).toBeNull();
        cleanup();
        vi.mocked(backend.GetConnections).mockResolvedValue(app.ConnectedPrograms.createFrom({programs: []}));
        const on = await open();
        await on.user.type(on.input, 'cullsnap');
        expect(await screen.findByRole('option', {name: /^Connected programs/})).toBeTruthy();
    });

    it('says when nothing matches', async () => {
        const { user } = await open();
        await user.keyboard('zzzz');

        expect(within(screen.getByRole('dialog')).getByText('Nothing found.')).toBeTruthy();
    });
});
