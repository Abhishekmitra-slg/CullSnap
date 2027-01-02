import {useState} from 'react';
import {
    ChooseConnectionFolder, PauseConnection, RemoveConnection, ResumeConnection, SetConnectionFolders,
    SetConnectionPermission,
} from '../../wailsjs/go/app/App';
import type {ConnectedProgram} from '../backend';
import {Switch} from '../settings/fields';
import settings from '../settings/settings.module.css';
import {Button} from '../ui/Button/Button';
import {Select} from '../ui/Select/Select';
import styles from './connect.module.css';
import {ProgramSetup} from './ProgramSetup';
import {ALLOW, ASK, OFF, OPENED, PARTS, programLabel, SHOWN, used} from './words';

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
    const {id, name} = program;

    const row = (step: Step) => {
        const stored = program.rows.find(r => r.group === step.group);
        if (!stored) return null;
        const titleId = `program-${id}-${step.group}`;
        const set = (value: string) => void change(() => SetConnectionPermission(id, step.group, value));
        const words: Record<string, string> = {off: OFF, ask: step.ask ?? ASK, allow: step.allow ?? ALLOW};
        return (
            <div key={step.group} className={styles.step}>
                <div>
                    <div id={titleId}>{step.title}</div>
                    <div id={`${titleId}-help`} className={settings.muted}>{step.help}</div>
                </div>
                <div className={styles.choice}>
                    {stored.choices.length === 2
                        ? <label>
                            <span className={settings.muted}>{words[stored.value]}</span>{' '}
                            <Switch labels={{'aria-labelledby': titleId, 'aria-describedby': `${titleId}-help`}}
                                checked={stored.value !== 'off'} onChange={on => set(on ? stored.choices[1] : 'off')} />
                        </label>
                        : <Select hideLabel label={`What it may do: ${step.title}`} value={stored.value} onChange={set}
                            options={stored.choices.map(value => ({value, label: words[value]}))} />}
                </div>
            </div>
        );
    };

    const picked = program.folders === 'picked';
    return (
        <div className={`${settings.block} ${styles.row}`}>
            <div className={settings.item}>
                <div>
                    <h4 className={styles.name}>{name}</h4>
                    <span className={settings.muted}>{programLabel(program.program)} · {used(program.lastUsed, program.paused)}</span>
                </div>
                <Button aria-expanded={open} aria-label={`${open ? 'Close' : 'Set up'} ${name}`} onClick={onToggle}>{open ? 'Close' : 'Set up'}</Button>
            </div>
            {open && <>
                <fieldset disabled={locked} className={`${settings.block} ${styles.plain}`}>
                    <legend className={settings.muted}>What {name} may see and do</legend>
                    {PARTS.map(part => (
                        <div key={part.title} className={settings.block}>
                            <div className={settings.group}>{part.title}</div>
                            {part.steps.map(row)}
                        </div>
                    ))}
                    <div className={settings.group}>Folders</div>
                    <p>{picked ? 'Only these folders, and what is in them:' : program.folders === 'opened' ? OPENED : SHOWN}</p>
                    {picked && <ul>{program.picked.map(folder => <li key={folder} className={settings.path}>{folder}</li>)}</ul>}
                    <div className={settings.buttons}>
                        {program.folders !== 'shown' && <Button onClick={() => void change(() => SetConnectionFolders(id, 'shown'))}>Only the folder shown</Button>}
                        {program.folders !== 'opened' && <Button onClick={() => void change(() => SetConnectionFolders(id, 'opened'))}>Every folder I open</Button>}
                        <Button onClick={() => void change(() => ChooseConnectionFolder(id))}>{picked ? 'Add a folder…' : 'Choose folders…'}</Button>
                    </div>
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
