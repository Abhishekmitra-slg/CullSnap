import {cleanup, render, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import * as backend from '../../../wailsjs/go/app/App';
import type {AgentAgreement, AgentConsent, AgentInfo, FoundAgent} from '../../backend';
import {Assistants} from './Assistants';
import {CUSTOM, SEES, locked, unlockedOnLinux} from './words';

vi.mock('../../../wailsjs/go/app/App');
vi.mock('../../../wailsjs/runtime/runtime', () => ({BrowserOpenURL: vi.fn(), ClipboardSetText: vi.fn(async () => true)}));

const codex = {id: 'codex', name: 'Codex', publisher: 'OpenAI', sendsTo: 'OpenAI', state: 'available', setUp: false, offered: true} as AgentInfo;
const consent = {version: 1, name: 'Codex', publisher: 'OpenAI', sendsTo: 'OpenAI', sees: ['pictures', 'marks'], canStill: 'It keeps one way.', custom: false} as AgentConsent;
const agreement = {id: 'codex', name: 'Codex', publisher: 'OpenAI', version: '2.18.0', agreement: 'a1', summary: 's', license: 'licence', links: [], command: 'npm install -g x', needs: 'Node.js 22 or later', offered: true, held: false} as unknown as AgentAgreement;

beforeEach(() => {
    for (const fn of Object.values(backend)) vi.mocked(fn as () => Promise<unknown>).mockReset().mockResolvedValue(undefined);
    vi.mocked(backend.GetAgents).mockResolvedValue([codex]);
    vi.mocked(backend.FindAgents).mockResolvedValue([]);
    vi.mocked(backend.GetAgentAgreement).mockResolvedValue(agreement);
    vi.mocked(backend.GetAgentConsent).mockResolvedValue(consent);
});

afterEach(cleanup);

function show() {
    render(<Assistants photoPath="" />);
    return userEvent.setup();
}

describe('Assistants', () => {
    it('installs only after the terms are accepted, and asks about photos apart', async () => {
        let finish = () => {};
        vi.mocked(backend.InstallAgent).mockReturnValue(new Promise<void>(resolve => { finish = resolve; }));
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Install'}));
        const install = within(await screen.findByRole('dialog', {name: 'Install Codex?'}));
        expect((install.getByRole('button', {name: 'Install'}) as HTMLButtonElement).disabled).toBe(true);
        await user.click(install.getByRole('checkbox', {name: /OpenAI’s terms for Codex/}));
        await user.click(install.getByRole('button', {name: 'Install'}));
        expect(backend.InstallAgent).toHaveBeenCalledWith('codex', 'a1');

        // The text can be read while it installs; the yes waits.
        const add = await screen.findByRole('button', {name: 'Add Codex'});
        expect((add as HTMLButtonElement).disabled).toBe(true);
        expect(backend.EnableAgent).not.toHaveBeenCalled();
        finish();
        await screen.findByText(SEES.pictures ?? '');
        await vi.waitFor(() => expect((add as HTMLButtonElement).disabled).toBe(false));
        await user.click(add);
        expect(backend.EnableAgent).toHaveBeenCalledWith('codex', 1);
    });

    it('does not offer the yes after a failed install', async () => {
        vi.mocked(backend.InstallAgent).mockRejectedValue('Installing did not work');
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Install'}));
        await user.click(await screen.findByRole('checkbox'));
        await user.click(within(screen.getByRole('dialog')).getByRole('button', {name: 'Install'}));
        expect((await screen.findByRole('alert')).textContent).toContain('Installing did not work');
        expect((screen.getByRole('button', {name: 'Add Codex'}) as HTMLButtonElement).disabled).toBe(true);
    });

    it('gives the command for one CullSnap may not install', async () => {
        vi.mocked(backend.GetAgentAgreement).mockResolvedValue({...agreement, name: 'Claude', held: true} as AgentAgreement);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Install'}));
        const dialog = within(await screen.findByRole('dialog', {name: 'Add Claude'}));
        expect(dialog.getByText('npm install -g x')).toBeTruthy();
        expect(dialog.queryByRole('checkbox')).toBeNull();
        expect(dialog.queryByRole('button', {name: 'Install'})).toBeNull();
        await user.click(dialog.getByRole('button', {name: 'Check again'}));
        expect(await dialog.findByText(/Not found yet/)).toBeTruthy();
    });

    it('says before the yes that nothing of a program added by hand is switched off', async () => {
        const chosen = {id: 'p1', agent: '', name: 'mine', path: '/x/mine'} as FoundAgent;
        vi.mocked(backend.ChooseCustomAgent).mockResolvedValue(chosen);
        vi.mocked(backend.GetAgentConsent).mockResolvedValue({...consent, name: 'mine', publisher: '', sendsTo: '', canStill: '', custom: true} as AgentConsent);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Add another assistant…'}));
        expect(await screen.findByText(CUSTOM)).toBeTruthy();
        await user.type(screen.getByRole('textbox'), '--acp{Enter}--quiet');
        await user.click(screen.getByRole('button', {name: 'Add mine'}));
        expect(backend.AddCustomAgent).toHaveBeenCalledWith('p1', ['--acp', '--quiet'], 1);
    });

    it('claims the lock only where the program is locked in', async () => {
        vi.mocked(backend.GetAgents).mockResolvedValue([{...codex, state: 'installed'} as AgentInfo]);
        vi.mocked(backend.GetAgentConsent).mockResolvedValue({...consent, locked: true} as AgentConsent);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Set up'}));
        expect(await screen.findByText(locked('Codex'))).toBeTruthy();
    });

    it('says on Linux when nothing but settings holds the program', async () => {
        vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (X11; Linux x86_64)');
        vi.mocked(backend.GetAgents).mockResolvedValue([{...codex, state: 'installed'} as AgentInfo]);
        vi.mocked(backend.GetAgentConsent).mockResolvedValue({...consent, locked: false} as AgentConsent);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Set up'}));
        expect(await screen.findByText(unlockedOnLinux('Codex'))).toBeTruthy();
        expect(screen.queryByText(locked('Codex'))).toBeNull();
        vi.restoreAllMocks();
    });

    it('adds a found program by the id of the search', async () => {
        vi.mocked(backend.FindAgents).mockResolvedValue([{id: 'p3', agent: 'codex', name: 'Codex', path: '/bin/codex-acp'} as FoundAgent]);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Use installed'}));
        await user.click(await screen.findByRole('button', {name: 'Add Codex'}));
        expect(backend.AddFoundAgent).toHaveBeenCalledWith('p3', 1);
    });

    it('removes only after it is asked about, and Cancel has the focus', async () => {
        vi.mocked(backend.GetAgents).mockResolvedValue([{...codex, state: 'installed'} as AgentInfo]);
        const user = show();
        await user.click(await screen.findByRole('button', {name: 'Remove'}));
        expect(backend.RemoveAgent).not.toHaveBeenCalled();
        const cancel = screen.getByRole('button', {name: 'Cancel'});
        expect(document.activeElement).toBe(cancel);
        await user.click(cancel);
        await user.click(screen.getByRole('button', {name: 'Remove'}));
        await user.click(screen.getByRole('button', {name: 'Remove Codex'}));
        expect(backend.RemoveAgent).toHaveBeenCalledWith('codex');
    });
});
