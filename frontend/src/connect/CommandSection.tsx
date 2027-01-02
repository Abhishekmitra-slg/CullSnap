import {useCallback, useEffect, useState} from 'react';
import {GetCommandInstall, InstallCommand, RemoveCommand} from '../../wailsjs/go/app/App';
import type {CommandInstall} from '../backend';
import {reportError} from '../errorLog';
import {messageOf} from '../settings/useSettings';
import settings from '../settings/settings.module.css';
import {Button} from '../ui/Button/Button';
import styles from './connect.module.css';

function state(command: CommandInstall): string {
    switch (command.state) {
    case 'installed': return 'Installed at';
    case 'needsRepair': return 'Does not start this CullSnap any more. Repair points it here again. It is at';
    case 'foreign': return 'There is another program called cullsnap, and CullSnap leaves it alone. It is at';
    default: return 'Not installed. Install puts it at';
    }
}

/** The `cullsnap` command for terminals and scripts. */
export function CommandSection() {
    const [command, setCommand] = useState<CommandInstall | null>(null);
    const [problem, setProblem] = useState<string | null>(null);

    const look = useCallback(() => GetCommandInstall().then(setCommand).catch(e => {
        reportError('connect: command', e);
        setProblem(messageOf(e));
    }), []);
    useEffect(() => { void look(); }, [look]);

    const run = async (work: () => Promise<void>) => {
        setProblem(null);
        try {
            await work();
        } catch (e) {
            reportError('connect: command', e);
            setProblem(messageOf(e));
        }
        await look();
    };

    return (
        <div className={`${settings.block} ${styles.row}`}>
            <h4 className={styles.name}>The <code>cullsnap</code> command</h4>
            <p className={settings.muted}>Lets your terminal and your scripts use CullSnap. Each needs to be added above.</p>
            {problem && <div role="alert" className={settings.failed}>{problem}</div>}
            {command && <>
                <p>{state(command)} <span className={settings.path}>{command.path}</span></p>
                {command.state === 'installed' && !command.onPath && <p className={settings.warning}>
                    Your terminal does not look there yet. Add that folder to your PATH.
                </p>}
                <div className={settings.buttons}>
                    {command.state === 'missing' && <Button onClick={() => void run(InstallCommand)}>Install the command</Button>}
                    {command.state === 'needsRepair' && <Button onClick={() => void run(InstallCommand)}>Repair</Button>}
                    {command.removable && <Button onClick={() => void run(RemoveCommand)}>Remove the command</Button>}
                </div>
            </>}
        </div>
    );
}
