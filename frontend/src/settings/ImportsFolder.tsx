import { useEffect, useState } from 'react';
import { FolderOpen } from 'lucide-react';
import { ChooseImportsFolder, GetImportsStatus, OpenFolderInFinder, UseDefaultImportsFolder } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { Button } from '../ui/Button/Button';
import { formatBytes } from './fields';
import { messageOf } from './useSettings';
import styles from './settings.module.css';

const folderIcon = <FolderOpen size={14} strokeWidth={1.5} />;

/** Where imported photos go, and what is there. A change applies at once. */
export function ImportsFolder() {
    const [imports, setImports] = useState<app.ImportsStatus | null>(null);
    const [problem, setProblem] = useState<string | null>(null);
    const [changing, setChanging] = useState(false);

    useEffect(() => {
        GetImportsStatus().then(setImports).catch(e => {
            console.error('[settings] failed to load the imports folder:', e);
            setProblem(messageOf(e));
        });
    }, []);

    const change = async (choose: () => Promise<app.ImportsStatus>) => {
        setChanging(true);
        setProblem(null);
        try {
            setImports(await choose());
        } catch (e) {
            console.error('[settings] failed to change the imports folder:', e);
            setProblem(messageOf(e));
        } finally {
            setChanging(false);
        }
    };

    const devices = Object.entries((imports?.deviceStats ?? {}) as Record<string, number>);
    return (
        <div className={styles.block}>
            {imports && <div className={styles.path}>{imports.dir}</div>}
            {imports?.syncProvider && <div className={styles.warning}>This folder syncs to {imports.syncProvider}</div>}
            <div className={styles.buttons}>
                {imports?.exists && (
                    <Button size="small" icon={folderIcon} onClick={() => void OpenFolderInFinder(imports.dir)}>Show in folder</Button>
                )}
                <Button size="small" busy={changing} onClick={() => void change(ChooseImportsFolder)}>Change…</Button>
                {imports && !imports.isDefault && (
                    <Button size="small" busy={changing} onClick={() => void change(UseDefaultImportsFolder)}>Use default</Button>
                )}
            </div>
            {/* Below the buttons, so that they stay put when a message appears. */}
            {imports?.problem && <div role="alert" className={styles.failed}>{imports.problem}</div>}
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
            {imports && <div className={styles.muted}>Total disk usage: {formatBytes(imports.totalBytes)}</div>}
            {devices.map(([serial, bytes]) => (
                <div key={serial} className={styles.item}>
                    <span>
                        {serial.length > 12 ? `${serial.slice(0, 12)}…` : serial}
                        <span className={styles.muted}> · {formatBytes(bytes)}</span>
                    </span>
                    <Button size="small" kind="quiet" icon={folderIcon} onClick={() => void OpenFolderInFinder(imports?.devicePaths[serial] ?? '')}>
                        Show in folder
                    </Button>
                </div>
            ))}
            {(imports?.earlierDirs ?? []).map(dir => (
                <div key={dir} className={styles.block}>
                    <div className={styles.warning}>
                        Photos you imported with earlier versions are still in the cache folder. Tools that clean up caches can delete them, so keep a copy elsewhere.
                    </div>
                    <div className={styles.path}>{dir}</div>
                    <div className={styles.buttons}>
                        <Button size="small" icon={folderIcon} onClick={() => void OpenFolderInFinder(dir)}>Show earlier imports</Button>
                    </div>
                </div>
            ))}
            {imports && !imports.totalBytes && !imports.earlierDirs?.length && <div className={styles.muted}>No imported photos yet</div>}
        </div>
    );
}
