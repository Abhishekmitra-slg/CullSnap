import { useEffect, useState, type ReactNode } from 'react';
import { Cloud, FileText, FolderOpen, HelpCircle, Info, Moon, Plus, Settings, Smartphone, Sun } from 'lucide-react';
import { FolderExists, GetRecentFolders, OpenLog, RemoveRecentFolder } from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { Menu, type MenuItem } from '../ui/Menu/Menu';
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
    /** What can be done with the open shoot. */
    actions?: ReactNode;
    theme: string;
    onToggleTheme: () => void;
    onOpenHelp: () => void;
    onOpenAbout: () => void;
    onOpenSettings: () => void;
}

const icon = { size: 16, strokeWidth: 1.5 };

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
        open(dir);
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
                                    <span className={styles.count}>{entry.count}</span>
                                </button>
                            </li>
                        ))}
                    </ul>
                    <div className={styles.actions}>{props.actions}</div>
                </>
            )}

            <div className={styles.foot}>
                <Button kind="quiet" size="small" icon={<Settings {...icon} />} onClick={props.onOpenSettings}>Settings</Button>
                <div className={styles.icons}>
                    <IconButton
                        label={`Switch to ${props.theme === 'dark' ? 'light' : 'dark'} mode`}
                        icon={props.theme === 'dark' ? <Sun {...icon} /> : <Moon {...icon} />}
                        onClick={props.onToggleTheme}
                    />
                    <IconButton label="Help" icon={<HelpCircle {...icon} />} onClick={props.onOpenHelp} />
                    <IconButton label="About" icon={<Info {...icon} />} onClick={props.onOpenAbout} />
                    <IconButton label="Open logs" icon={<FileText {...icon} />} onClick={() => void OpenLog()} />
                </div>
            </div>
        </nav>
    );
}
