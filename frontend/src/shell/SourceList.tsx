import { useEffect, useState, type ReactNode } from 'react';
import { Cloud, FolderOpen, Plus, Settings, Smartphone, Keyboard } from 'lucide-react';
import { FolderExists, GetRecentFolders, RemoveRecentFolder } from '../../wailsjs/go/app/App';
import { newChoice } from '../hooks/latestChoice';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { baseName } from '../paths';
import { formatCount } from '../numbers';
import { Button } from '../ui/Button/Button';
import { Menu, type MenuItem } from '../ui/Menu/Menu';
import { sortPeople, type Person } from '../people/people';
import { PersonPicture } from '../people/PersonPicture';
import styles from './SourceList.module.css';

/** A line of the list of what to look at in the open shoot. */
export interface SourceEntry {
    id: string;
    label: string;
    /** Left out while it is not known. */
    count?: number;
    current: boolean;
    onSelect: () => void;
}

interface SourceListProps {
    currentDir: string;
    onOpenDir: (dir: string) => void;
    onChooseFolder: () => void;
    onOpenCloud: () => void;
    /** Left out where devices can't be read. */
    onOpenDevice?: () => void;
    entries: SourceEntry[];
    /** The people of the open shoot; the first few are listed. */
    people: Person[];
    filteredPeople: number[];
    onShowPerson: (id: number) => void;
    onShowPeople: () => void;
    /** What can be done with the open shoot. */
    actions?: ReactNode;
    onOpenHelp: () => void;
    onOpenSettings: () => void;
}

const icon = { size: 16, strokeWidth: 1.5 };
const LISTED_PEOPLE = 6;

// The folders opened before, and the one of them that turned out to be gone.
function useRecentFolders(currentDir: string, open: (dir: string) => void) {
    const [recents, setRecents] = useState<string[]>([]);
    const [gone, setGone] = useState('');

    const load = () => {
        GetRecentFolders()
            .then(folders => setRecents(folders || []))
            .catch(e => console.error('[sources] failed to list recent folders:', e));
    };
    useEffect(load, [currentDir]);
    // Imports of earlier versions get a new place during startup or "Move now".
    useBackendEvent('app-ready', load);
    useBackendEvent('imports-moved', load);

    const choose = async (dir: string) => {
        // Looking can take long on a sleeping drive, and a newer choice wins.
        const stillWanted = newChoice();
        setGone('');
        try {
            // Only a clear "no": the scan itself reports every other trouble.
            if (await FolderExists(dir) === false) {
                setGone(dir);
                return;
            }
        } catch (e) {
            console.error('[sources] failed to look for the folder:', e);
        }
        if (stillWanted()) open(dir);
    };
    const remove = async (dir: string) => {
        try {
            await RemoveRecentFolder(dir);
            setGone('');
            load();
        } catch (e) {
            console.error('[sources] failed to remove the folder from the list:', e);
        }
    };

    return { recents, gone, choose, remove };
}

/** The sidebar: where photos come from and what of them to look at. */
export function SourceList(props: SourceListProps) {
    const { recents, gone, choose, remove } = useRecentFolders(props.currentDir, props.onOpenDir);

    const sources: MenuItem[] = [
        { label: 'Folder…', icon: <FolderOpen {...icon} />, onSelect: props.onChooseFolder },
        ...(props.onOpenDevice ? [{ label: 'Device…', icon: <Smartphone {...icon} />, onSelect: props.onOpenDevice }] : []),
        { label: 'Cloud albums…', icon: <Cloud {...icon} />, onSelect: props.onOpenCloud },
    ];

    return (
        <nav className={styles.list} aria-label="Sources">
            <h2 className={styles.heading}>Sources</h2>
            <ul className={styles.recents}>
                {recents.map(dir => (
                    <li key={dir}>
                        <button
                            type="button"
                            className={styles.entry}
                            title={dir}
                            aria-current={dir === props.currentDir ? 'true' : undefined}
                            onClick={() => void choose(dir)}
                        >
                            <span className={styles.label}>{baseName(dir)}</span>
                        </button>
                        {gone === dir && (
                            <div className={styles.gone} role="alert">
                                <p>This folder can’t be found. Its drive may not be plugged in.</p>
                                <Button size="small" onClick={() => void remove(dir)}>Remove from list</Button>
                            </div>
                        )}
                    </li>
                ))}
                {recents.length === 0 && <li className={styles.none}>No recent folders</li>}
            </ul>
            <Menu
                label="Add photos"
                items={sources}
                trigger={<Button kind="quiet" size="small" icon={<Plus {...icon} />}>Add photos</Button>}
            />

            {props.currentDir && (
                <>
                    <h2 className={styles.heading}>This shoot</h2>
                    <ul>
                        {props.entries.map(entry => (
                            <li key={entry.id}>
                                <button
                                    type="button"
                                    className={styles.entry}
                                    aria-current={entry.current ? 'true' : undefined}
                                    onClick={entry.onSelect}
                                >
                                    <span className={styles.label}>{entry.label}</span>
                                    <span className={styles.count}>{entry.count !== undefined && formatCount(entry.count)}</span>
                                </button>
                            </li>
                        ))}
                    </ul>
                    {props.people.length > 0 && (
                        <>
                            <h2 className={styles.heading}>People</h2>
                            <ul>
                                {sortPeople(props.people).slice(0, LISTED_PEOPLE).map(person => (
                                    <li key={person.id}>
                                        <button
                                            type="button"
                                            className={styles.entry}
                                            aria-pressed={props.filteredPeople.includes(person.id)}
                                            onClick={() => props.onShowPerson(person.id)}
                                        >
                                            <span className={styles.picture}><PersonPicture person={person} /></span>
                                            <span className={styles.label}>{person.label}</span>
                                            <span className={styles.count}>{formatCount(person.count)}</span>
                                        </button>
                                    </li>
                                ))}
                                <li>
                                    <button type="button" className={styles.entry} onClick={props.onShowPeople}>
                                        <span className={styles.label}>All people</span>
                                    </button>
                                </li>
                            </ul>
                        </>
                    )}
                    <div className={styles.actions}>{props.actions}</div>
                </>
            )}

            <div className={styles.foot}>
                <Button kind="quiet" size="small" icon={<Settings {...icon} />} onClick={props.onOpenSettings}>Settings</Button>
                <Button kind="quiet" size="small" icon={<Keyboard {...icon} />} onClick={props.onOpenHelp}>Shortcuts</Button>
            </div>
        </nav>
    );
}
