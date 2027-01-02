import {useState} from 'react';
import {
    ChooseConnectionFolder, PauseConnection, RemoveConnection, RemoveConnectionFolder, ResumeConnection, SetConnectionFolders,
    SetConnectionPermission,
} from '../../wailsjs/go/app/App';
import type {ConnectedProgram} from '../backend';
import {Switch} from '../settings/fields';
import settings from '../settings/settings.module.css';
import {Button} from '../ui/Button/Button';
import styles from './connect.module.css';
import {ProgramSetup} from './ProgramSetup';
import {ALLOW, ASK, OFF, OPENED, PARTS, PICKED, programLabel, SHOWN, summary, used} from './words';

interface ProgramRowProps {
    program: ConnectedProgram;
    /** Another window has the programs: nothing can be changed here. */
    locked: boolean;
    open: boolean;
    onToggle: () => void;
    change: (work: () => Promise<unknown>) => Promise<void>;
}

type Step = (typeof PARTS)[number]['steps'][number];

/** One connected program. Its settings show under it when asked for. */
export function ProgramRow({program, locked, open, onToggle, change}: ProgramRowProps) {
    const [removing, setRemoving] = useState(false);
    // The folder choice that is marked but not yet in force. An arrow key on the
    // radio buttons chooses at once, so a choice alone must not change anything.
    const [pending, setPending] = useState<string | null>(null);
    const {id, name} = program;

    const row = (step: Step) => {
        const stored = program.rows.find(r => r.group === step.group);
        if (!stored) return null;
        const titleId = `program-${id}-${step.group}`;
        const set = (value: string) => void change(() => SetConnectionPermission(id, step.group, value));
        // Every row is on or off; what "on" means differs: it reads, or it asks.
        const on = stored.choices.find(value => value !== 'off') ?? 'off';
        // Faces come from the photos, and the backend refuses them without.
        const blocked = step.group === 'faces' && program.rows.find(r => r.group === 'photos')?.value === 'off';
        const word = stored.value === 'off' ? OFF : stored.value === 'ask' ? step.ask ?? ASK : ALLOW;
        return (
            <div key={step.group} className={styles.step}>
                <div>
                    <div id={titleId}>{step.title}</div>
                    <div id={`${titleId}-help`} className={settings.muted}>{blocked ? 'Off because Photos is off.' : step.help}</div>
                </div>
                <label className={styles.choice}>
                    <span className={settings.muted}>{word}</span>{' '}
                    <Switch labels={{'aria-labelledby': titleId, 'aria-describedby': `${titleId}-help`}}
                        checked={stored.value !== 'off'} disabled={blocked} onChange={checked => set(checked ? on : 'off')} />
                </label>
            </div>
        );
    };

    const picked = program.folders === 'picked';
    const folders = [
        {value: 'shown', label: SHOWN, confirm: 'Use only the folder shown', apply: () => SetConnectionFolders(id, 'shown')},
        {value: 'opened', label: OPENED, confirm: 'Allow every folder I open', apply: () => SetConnectionFolders(id, 'opened')},
        {value: 'picked', label: PICKED, confirm: 'Choose a folder…', apply: () => ChooseConnectionFolder(id)},
    ];
    const chosen = folders.find(folder => folder.value === pending);
    return (
        <div className={`${settings.block} ${styles.row}`}>
            <div className={settings.item}>
                <div>
                    <h4 className={styles.name}>{name}</h4>
                    <span className={settings.muted}>{programLabel(program.program)} · {used(program.lastUsed, program.paused)}</span>
                </div>
                <Button aria-expanded={open} aria-label={`${open ? 'Hide details' : 'Details'} of ${name}`} onClick={onToggle}>
                    {open ? 'Hide details' : 'Details'}
                </Button>
            </div>
            {open && <>
                <fieldset disabled={locked} className={`${settings.block} ${styles.plain}`}>
                    <legend>{summary(name, program.rows)}</legend>
                    {PARTS.map(part => (
                        <div key={part.title} className={settings.block}>
                            <div className={settings.group}>{part.title}</div>
                            {part.steps.map(row)}
                        </div>
                    ))}
                    <fieldset className={`${settings.block} ${styles.plain} ${styles.folders}`}>
                        <legend className={settings.group}>Folders</legend>
                        {folders.map(folder => (
                            <label key={folder.value} className={styles.folder}>
                                <input type="radio" name={`folders-${id}`} checked={(pending ?? program.folders) === folder.value}
                                    onChange={() => setPending(folder.value === program.folders ? null : folder.value)} />
                                {folder.label}
                            </label>
                        ))}
                        {chosen && <>
                            <p className={settings.muted}>Not in force yet.</p>
                            <div className={settings.buttons}>
                                <Button onClick={() => { setPending(null); void change(chosen.apply); }}>{chosen.confirm}</Button>
                                <Button onClick={() => setPending(null)}>Keep as it is</Button>
                            </div>
                        </>}
                        {picked && !chosen && <>
                            {program.picked.length === 0 && <p>No folder is chosen, so it can’t work on any.</p>}
                            <ul>{program.picked.map(folder => (
                                <li key={folder} className={settings.item}>
                                    <span className={settings.path}>{folder}</span>
                                    <Button size="small" aria-label={`Remove ${folder}`} onClick={() => void change(() => RemoveConnectionFolder(id, folder))}>Remove</Button>
                                </li>
                            ))}</ul>
                            <div className={settings.buttons}>
                                <Button onClick={() => void change(() => ChooseConnectionFolder(id))}>Add a folder…</Button>
                            </div>
                        </>}
                    </fieldset>
                </fieldset>
                <ProgramSetup program={program} />
                <div className={settings.buttons}>
                    <Button disabled={locked} onClick={() => void change(() => program.paused ? ResumeConnection(id) : PauseConnection(id))}>
                        {program.paused ? 'Resume' : 'Pause'}
                    </Button>
                    {removing
                        ? <>
                            <span>Remove {name}? Take CullSnap out of its settings too.</span>
                            <Button kind="danger" onClick={() => void change(() => RemoveConnection(id))}>Remove</Button>
                            <Button onClick={() => setRemoving(false)}>Keep</Button>
                        </>
                        : <Button disabled={locked} onClick={() => setRemoving(true)}>Remove…</Button>}
                </div>
            </>}
        </div>
    );
}
