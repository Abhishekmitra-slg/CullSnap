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
        {group: 'marks', value: 'ask', choices: ['off', 'ask']},
        {group: 'move', value: 'ask', choices: ['off', 'ask']},
    ],
} as unknown as ConnectedProgram;
const all = (programs: ConnectedProgram[], elsewhere = false) => ({elsewhere, programs}) as Programs;

beforeEach(() => {
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    vi.mocked(backend.GetConnections).mockResolvedValue(all([program]));
    vi.mocked(backend.GetConnectionConsent).mockResolvedValue({version: 1, sees: ['File names'], notes: ['It sees the folder.']} as ProgramConsent);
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
    await user.click(await screen.findByRole('button', {name: 'Details of Nightly'}));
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
        await user.click(dialog.getByRole('button', {name: 'Add Claude Code'}));
        expect(backend.AddConnection).toHaveBeenCalledWith('Claude Code', 'claude-code', 1);
        // It opens, with what to give the program.
        await screen.findByText('claude mcp add cullsnap');
    });

    it('stores a change of a row with the value the backend offers', async () => {
        const user = await setUp();
        await user.click(screen.getByRole('checkbox', {name: 'Photos'}));
        expect(backend.SetConnectionPermission).toHaveBeenCalledWith('c123456', 'photos', 'off');
        expect(screen.getByText('Suggests, I review')).toBeTruthy();
        await user.click(screen.getByRole('checkbox', {name: 'Marks and ratings'}));
        expect(backend.SetConnectionPermission).toHaveBeenCalledWith('c123456', 'marks', 'off');
    });

    it('switches moving between off and asking, and never further', async () => {
        const user = await setUp();
        await user.click(screen.getByRole('checkbox', {name: 'Move aside'}));
        expect(backend.SetConnectionPermission).toHaveBeenCalledWith('c123456', 'move', 'off');
        expect(screen.getByText('Asks me each time')).toBeTruthy();
    });

    it('marks the folder choice in force and asks for a folder when folders are chosen', async () => {
        const user = await setUp();
        expect((screen.getByRole('radio', {name: 'The folder that CullSnap shows'}) as HTMLInputElement).checked).toBe(true);
        // A choice alone, as an arrow key makes it, changes nothing.
        await user.click(screen.getByRole('radio', {name: /Every folder I have opened/}));
        await user.click(screen.getByRole('radio', {name: 'Only folders I choose'}));
        expect(backend.SetConnectionFolders).not.toHaveBeenCalled();
        expect(backend.ChooseConnectionFolder).not.toHaveBeenCalled();
        await user.click(screen.getByRole('button', {name: 'Choose a folder…'}));
        expect(backend.ChooseConnectionFolder).toHaveBeenCalledWith('c123456');
    });

    it('widens to every folder only on its own press, and takes one folder off', async () => {
        vi.mocked(backend.GetConnections).mockResolvedValue(all([{...program, folders: 'picked', picked: ['/a', '/b']} as unknown as ConnectedProgram]));
        const user = await setUp();
        await user.click(screen.getByRole('button', {name: 'Take off /a'}));
        expect(backend.RemoveConnectionFolder).toHaveBeenCalledWith('c123456', '/a');
        await user.click(screen.getByRole('radio', {name: /Every folder I have opened/}));
        await user.click(screen.getByRole('button', {name: 'Allow every folder I open'}));
        expect(backend.SetConnectionFolders).toHaveBeenCalledWith('c123456', 'opened');
    });

    it('turns faces off with the photos, and says why', async () => {
        const rows = [{group: 'photos', value: 'off', choices: ['off', 'allow']}, {group: 'faces', value: 'off', choices: ['off', 'allow']}];
        vi.mocked(backend.GetConnections).mockResolvedValue(all([{...program, rows} as unknown as ConnectedProgram]));
        await setUp();
        expect(screen.getByRole('checkbox', {name: 'Faces'}).matches(':disabled')).toBe(true);
        expect(screen.getByText('Off because Photos is off.')).toBeTruthy();
    });

    it('sums up what the program may do and says when it was never used', async () => {
        await setUp();
        expect(screen.getByText(/^Nightly can see your photos, suggests marks and asks before anything else\.$/)).toBeTruthy();
        expect(screen.getByText(/Not used yet/)).toBeTruthy();
    });

    it('gives the line that puts the command on the PATH', async () => {
        vi.mocked(backend.GetCommandInstall).mockResolvedValue({state: 'installed', path: '/home/sam/.local/bin/cullsnap', removable: true, onPath: false} as CommandInstall);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Copy the line'}));
        expect(ClipboardSetText).toHaveBeenCalledWith(`export PATH='/home/sam/.local/bin':"$PATH"`);
    });

    it('keeps a quote in the home folder inside the PATH line', async () => {
        vi.mocked(backend.GetCommandInstall).mockResolvedValue({state: 'installed', path: "/home/o'brien/bin/cullsnap", removable: true, onPath: false} as CommandInstall);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Copy the line'}));
        expect(ClipboardSetText).toHaveBeenCalledWith(`export PATH='/home/o'\\''brien/bin':"$PATH"`);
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
