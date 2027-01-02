import {useCallback, useEffect, useRef, useState} from 'react';
import {
    AddCustomAgent, AddFoundAgent, ChooseCustomAgent, EnableAgent, FindAgents, GetAgents, InstallAgent, RemoveAgent,
} from '../../../wailsjs/go/app/App';
import {assistantSendsTo} from '../../aiWords';
import type {AgentAgreement, AgentInfo, FoundAgent} from '../../backend';
import {reportError} from '../../errorLog';
import {messageOf} from '../../settings/useSettings';
import {Button} from '../../ui/Button/Button';
import {toast} from '../../ui/Toast/toast';
import settings from '../../settings/settings.module.css';
import {InstallDialog} from './InstallDialog';
import {OwnAssistant} from './OwnAssistant';
import {SetupSheet} from './SetupSheet';
import styles from './setup.module.css';

/** What is open over the settings. */
type Open =
    | {kind: 'install'; id: string}
    // The yes of an assistant that is installed, or being installed.
    | {kind: 'enable'; id: string; secondStep?: boolean; installing?: boolean; blocked?: string}
    | {kind: 'found'; found: FoundAgent}
    | {kind: 'custom'; found: FoundAgent};

const STATES: Record<string, string> = {
    outdated: 'Has to be installed again',
    missing: 'Its program is not where it was',
    unsafe: 'Other users of this computer can change its program',
};

function stateText(agent: AgentInfo, found?: FoundAgent): string {
    if (agent.setUp) {
        if (agent.tooOld) return 'Added. This version is too old: update it';
        if (agent.newerThanTried || agent.versionUnknown) return 'Added. Not tried with this version';
        return 'Added';
    }
    if (agent.state === 'installed' || agent.state === 'found') return 'Not set up';
    if (STATES[agent.state]) return STATES[agent.state];
    if (found) return `Already on this computer: ${found.path}`;
    return 'Not added';
}

/** The separate programs that can be asked about photos. */
export function Assistants({photoPath}: {photoPath: string}) {
    const [agents, setAgents] = useState<AgentInfo[] | null>(null);
    const [found, setFound] = useState<FoundAgent[]>([]);
    const [open, setOpen] = useState<Open | null>(null);
    // Remove forgets the yes and deletes files, so it is asked about in the row.
    const [removing, setRemoving] = useState('');
    const focus = useCallback((button: HTMLButtonElement | null) => button?.focus(), []);
    const [args, setArgs] = useState('');
    const [problem, setProblem] = useState<string | null>(null);
    // The install runs on when the sheet is closed, and then says so itself.
    const watching = useRef('');

    const reload = useCallback(() => GetAgents().then(setAgents).catch(e => {
        reportError('assistant: list', e);
        setProblem(messageOf(e));
    }), []);
    const look = useCallback(() => FindAgents().then(setFound).catch(e => reportError('assistant: find', e)), []);
    useEffect(() => {
        void reload();
        void look();
    }, [reload, look]);

    const close = () => {
        watching.current = '';
        setOpen(null);
        setArgs('');
        void reload();
        // Each search offers anew, so what was offered before it can't be added.
        void look();
    };
    const done = async (change: Promise<void>) => {
        await change;
        close();
    };

    const install = (agreement: AgentAgreement) => {
        const {id, name} = agreement;
        watching.current = id;
        setOpen({kind: 'enable', id, secondStep: true, installing: true});
        const settle = (blocked?: string) => setOpen(now =>
            now?.kind === 'enable' && now.id === id ? {...now, installing: false, blocked} : now);
        InstallAgent(id, agreement.agreement).then(() => {
            if (watching.current === id) settle();
            else toast.show({title: `${name} is installed`, detail: 'Set it up in Settings under AI.', kind: 'success'});
            void reload();
        }).catch(e => {
            reportError('assistant: install', e);
            if (watching.current === id) settle(messageOf(e));
            else toast.show({title: `${name} was not installed`, detail: messageOf(e), kind: 'error'});
            void reload();
        });
    };

    const remove = async (id: string) => {
        setRemoving('');
        setProblem(null);
        try {
            await RemoveAgent(id);
        } catch (e) {
            reportError('assistant: remove', e);
            setProblem(messageOf(e));
        }
        void reload();
        void look();
    };
    const choose = async () => {
        setProblem(null);
        try {
            const chosen = await ChooseCustomAgent();
            if (!chosen) return;
            if (chosen.agent && chosen.tooOld) setProblem(`${chosen.name} ${chosen.version} is too old. Update it first.`);
            else setOpen({kind: chosen.agent ? 'found' : 'custom', found: chosen});
        } catch (e) {
            reportError('assistant: choose', e);
            setProblem(messageOf(e));
        }
    };

    if (!agents) return problem ? <div role="alert" className={settings.failed}>{problem}</div> : null;
    const usable = (id: string) => found.find(one => one.agent === id && !one.tooOld);
    return (
        <div className={settings.block}>
            <OwnAssistant photoPath={photoPath} />
            <p className={settings.muted}>
                Made by other companies. They use your own account or key with that company, not the keys of your AI providers.
                CullSnap switches off what it can and can’t limit what they cost.
            </p>
            {agents.map(agent => {
                const here = usable(agent.id);
                const added = agent.setUp || ['installed', 'found', 'missing', 'unsafe', 'outdated'].includes(agent.state);
                return (
                    <div key={agent.id} role="group" aria-label={agent.name} className={`${settings.block} ${styles.row}`}>
                        <div className={settings.item}>
                            <span>
                                <strong>{agent.name}</strong> · {stateText(agent, here)}{agent.updated && ' · updated since you added it'}
                            </span>
                            <span className={settings.muted}>{agent.publisher}</span>
                        </div>
                        <div className={settings.muted}>{assistantSendsTo(agent.name, agent.sendsTo, false)}</div>
                        <div className={settings.buttons}>
                            {!agent.setUp && (agent.state === 'installed' || agent.state === 'found') &&
                                <Button size="small" onClick={() => setOpen({kind: 'enable', id: agent.id})}>Set up</Button>}
                            {!agent.setUp && here && !['installed', 'found'].includes(agent.state) &&
                                <Button size="small" onClick={() => setOpen({kind: 'found', found: here})}>Use installed</Button>}
                            {!agent.custom && (agent.state === 'available' || agent.state === 'outdated') &&
                                <Button size="small" onClick={() => setOpen({kind: 'install', id: agent.id})}>
                                    {agent.held || !agent.offered ? 'Add…' : 'Install'}
                                </Button>}
                            {(added || agent.leftovers) && removing !== agent.id &&
                                <Button size="small" kind="quiet" onClick={() => setRemoving(agent.id)}>Remove</Button>}
                        </div>
                        {removing === agent.id && <div role="group" aria-label={`Remove ${agent.name}?`} className={settings.block}>
                            <p>Remove {agent.name}? CullSnap forgets that you added it and deletes the copy it installed. A program you installed yourself stays.</p>
                            <div className={settings.buttons}>
                                <Button ref={focus} size="small" onClick={() => setRemoving('')}>Cancel</Button>
                                <Button size="small" kind="danger" onClick={() => void remove(agent.id)}>Remove {agent.name}</Button>
                            </div>
                        </div>}
                    </div>
                );
            })}
            <div className={settings.buttons}>
                <Button size="small" kind="quiet" onClick={() => void choose()}>Add another assistant…</Button>
            </div>
            {problem && <div role="alert" className={settings.failed}>{problem}</div>}

            {open?.kind === 'install' && <InstallDialog id={open.id} onInstall={install}
                onFound={one => setOpen({kind: 'found', found: one})} onClose={close} />}
            {open?.kind === 'enable' && <SetupSheet id={open.id} photoPath={photoPath} secondStep={open.secondStep}
                installing={open.installing} blocked={open.blocked} onCancel={close}
                onAdd={version => done(EnableAgent(open.id, version))} />}
            {open?.kind === 'found' && <SetupSheet id={open.found.id} photoPath={photoPath} onCancel={close}
                onAdd={version => done(AddFoundAgent(open.found.id, version))} />}
            {open?.kind === 'custom' && (
                <SetupSheet id={open.found.id} photoPath={photoPath} onCancel={close}
                    onAdd={version => done(AddCustomAgent(open.found.id, args.split('\n').map(a => a.trim()).filter(Boolean), version))}>
                    <label className={styles.field}>
                        Arguments it is started with, one per line
                        <textarea rows={3} value={args} spellCheck={false} onChange={e => setArgs(e.target.value)} />
                    </label>
                    <p className={styles.address}>{open.found.path}</p>
                </SetupSheet>
            )}
        </div>
    );
}
