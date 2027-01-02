import {useCallback, useEffect, useState} from 'react';
import {GetConnections} from '../../wailsjs/go/app/App';
import type {ConnectedProgram, ConnectedPrograms as Programs} from '../backend';
import {reportError} from '../errorLog';
import {messageOf} from '../settings/useSettings';
import settings from '../settings/settings.module.css';
import {Button} from '../ui/Button/Button';
import {AddProgram} from './AddProgram';
import {CommandSection} from './CommandSection';
import {ProgramRow} from './ProgramRow';
import {INTRO} from './words';

/** Settings, AI, Connected programs: who is let in, and what each may see and do. */
export function ConnectedPrograms() {
    const [all, setAll] = useState<Programs | null>(null);
    const [problem, setProblem] = useState<string | null>(null);
    const [adding, setAdding] = useState(false);
    const [open, setOpen] = useState<string | null>(null);

    const reload = useCallback(() => GetConnections()
        .then(found => setAll(found))
        .catch(e => {
            reportError('connect: list', e);
            setProblem(messageOf(e));
        }), []);
    useEffect(() => { void reload(); }, [reload]);

    // Every change goes through here, so that a refusal is said and the rows show what is stored.
    const change = useCallback(async (work: () => Promise<unknown>) => {
        setProblem(null);
        try {
            await work();
        } catch (e) {
            reportError('connect: change', e);
            setProblem(messageOf(e));
        }
        await reload();
    }, [reload]);

    const added = (program: ConnectedProgram) => {
        setAdding(false);
        setOpen(program.id);
        void reload();
    };

    return (
        <div className={settings.block}>
            <p className={settings.muted}>{INTRO}</p>
            {problem && <div role="alert" className={settings.failed}>{problem}</div>}
            {all?.elsewhere && <p className={settings.warning}>Another CullSnap window has your connected programs. Change them there.</p>}
            {all && !all.elsewhere && <div className={settings.buttons}><Button onClick={() => setAdding(true)}>Add a program…</Button></div>}
            {all?.programs.map(program => (
                <ProgramRow key={program.id} program={program} locked={all.elsewhere} change={change}
                    open={open === program.id} onToggle={() => setOpen(open === program.id ? null : program.id)} />
            ))}
            {all && <CommandSection />}
            {adding && <AddProgram onAdded={added} onClose={() => setAdding(false)} />}
        </div>
    );
}
