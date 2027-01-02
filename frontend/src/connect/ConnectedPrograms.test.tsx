import {cleanup, render, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {ClipboardSetText} from '../../wailsjs/runtime/runtime';
import type {CommandInstall, ConnectedProgram, ConnectedPrograms as Programs, ProgramConsent, ProgramEntry} from '../backend';
import {ConnectedPrograms} from './ConnectedPrograms';

vi.mock('../../wailsjs/go/app/App');
vi.mock('../../wailsjs/runtime/runtime', () => ({ClipboardSetText: vi.fn(async () => true)}));

const program = {
    id: 'c123456', name: 'Nightly', program: 'claude-code', paused: false, lastUsed: '', folders: 'shown', picked: [],
    rows: [
        {group: 'photos', value: 'allow', choices: ['off', 'allow']},
        {group: 'marks', value: 'ask', choices: ['off', 'ask', 'allow']},
        {group: 'move', value: 'ask', choices: ['off', 'ask']},
    ],
} as unknown as ConnectedProgram;
const all = (programs: ConnectedProgram[], elsewhere = false) => ({elsewhere, programs}) as Programs;

beforeEach(() => {
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    vi.mocked(backend.GetConnections).mockResolvedValue(all([program]));
    vi.mocked(backend.GetConnectionConsent).mockResolvedValue({version: 1, text: 'It sees the folder.'} as ProgramConsent);
    vi.mocked(backend.GetConnectionEntry).mockResolvedValue({kind: 'command', text: 'claude mcp add cullsnap'} as ProgramEntry);
    vi.mocked(backend.GetCommandInstall).mockResolvedValue({state: 'missing', path: '/home/sam/.local/bin/cullsnap', removable: false, onPath: true} as CommandInstall);
});

afterEach(cleanup);

function show() {
    render(<ConnectedPrograms />);
    return userEvent.setup();
}

async function setUp() {
    const user = show();
    await user.click(await screen.findByRole('button', {name: 'Set up Nightly'}));
    return user;
}

describe('ConnectedPrograms', () => {
    it('adds a program only after the text was shown, with the version agreed to', async () => {
        vi.mocked(backend.AddConnection).mockResolvedValue(program);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Add a program…'}));
        const dialog = within(await screen.findByRole('dialog', {name: 'Add a program'}));
        await dialog.findByText('It sees the folder.');
        expect(document.activeElement).toBe(dialog.getByRole('button', {name: 'Cancel'}));
        await user.click(dialog.getByRole('button', {name: 'Add'}));
        expect(backend.AddConnection).toHaveBeenCalledWith('Claude Code', 'claude-code', 1);
        // It opens, with what to give the program.
        await screen.findByText('claude mcp add cullsnap');
    });

    it('offers each row only the values the backend gives, and stores a change', async () => {
        const user = await setUp();
        await user.click(screen.getByRole('checkbox', {name: 'Photos'}));
        expect(backend.SetConnectionPermission).toHaveBeenCalledWith('c123456', 'photos', 'off');
        await user.click(screen.getByRole('combobox', {name: 'What it may do: Marks and ratings'}));
        await user.click(await screen.findByRole('option', {name: 'Marks by itself'}));
        expect(backend.SetConnectionPermission).toHaveBeenCalledWith('c123456', 'marks', 'allow');
    });

    it('switches moving between off and asking, and never further', async () => {
        const user = await setUp();
        await user.click(screen.getByRole('checkbox', {name: 'Move aside'}));
        expect(backend.SetConnectionPermission).toHaveBeenCalledWith('c123456', 'move', 'off');
        expect(screen.getByText('Asks me each time')).toBeTruthy();
    });

    it('says when a change is refused', async () => {
        vi.mocked(backend.SetConnectionPermission).mockRejectedValue('This program is no longer connected');
        const user = await setUp();
        await user.click(screen.getByRole('checkbox', {name: 'Photos'}));
        expect((await screen.findByRole('alert')).textContent).toContain('no longer connected');
    });

    it('asks before it removes a program', async () => {
        const user = await setUp();
        await user.click(screen.getByRole('button', {name: 'Remove…'}));
        expect(backend.RemoveConnection).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', {name: 'Remove'}));
        expect(backend.RemoveConnection).toHaveBeenCalledWith('c123456');
    });

    it('copies the command and installs the cullsnap command', async () => {
        const user = await setUp();
        await user.click(await screen.findByRole('button', {name: 'Copy'}));
        expect(ClipboardSetText).toHaveBeenCalledWith('claude mcp add cullsnap');
        await user.click(screen.getByRole('button', {name: 'Install the command'}));
        expect(backend.InstallCommand).toHaveBeenCalled();
    });

    it('changes nothing while another window has the programs', async () => {
        vi.mocked(backend.GetConnections).mockResolvedValue(all([program], true));
        await setUp();
        expect(screen.queryByRole('button', {name: 'Add a program…'})).toBeNull();
        expect(screen.getByRole('button', {name: 'Pause'}).matches(':disabled')).toBe(true);
        expect(screen.getByRole('checkbox', {name: 'Photos'}).matches(':disabled')).toBe(true);
    });
});
