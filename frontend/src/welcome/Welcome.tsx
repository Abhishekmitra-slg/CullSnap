import { Cloud, FolderOpen, Image as ImageIcon, Smartphone } from 'lucide-react';
import type { app } from '../../wailsjs/go/models';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import { Logo } from '../ui/Logo/Logo';
import { useRecentShoots, type FolderState } from './useRecentShoots';
import styles from './Welcome.module.css';

export interface WelcomeProps {
    onOpenDir: (dir: string) => void;
    onChooseFolder: () => void;
    /** Left out where devices can't be read. */
    onOpenDevice?: () => void;
    onOpenCloud: () => void;
}

const icon = { size: 16, strokeWidth: 1.5 };

const TROUBLE: Record<FolderState, string> = {
    missing: 'Not found. Its drive may not be plugged in.',
    slow: 'Its drive is not answering.',
};

// "212 photos · 4 Oct 2026", with only what is known.
function facts(shoot: app.RecentShoot): string {
    const parts = [];
    if (shoot.photos >= 0) parts.push(`${shoot.photos} ${shoot.photos === 1 ? 'photo' : 'photos'}`);
    if (shoot.date) parts.push(new Date(shoot.date).toLocaleDateString(undefined, { dateStyle: 'medium' }));
    return parts.join(' · ');
}

function Card({ shoot, state, onChoose, onRemove }: {
    shoot: app.RecentShoot;
    state: FolderState | undefined;
    onChoose: () => void;
    onRemove: () => void;
}) {
    return (
        <li className={styles.card}>
            <button type="button" className={styles.open} title={shoot.path} onClick={onChoose}>
                <span className={styles.cover}>
                    {shoot.cover
                        ? <img src={mediaURL(shoot.cover)} alt="" loading="lazy" />
                        : <ImageIcon size={24} strokeWidth={1.5} aria-hidden="true" />}
                </span>
                <span className={styles.name}>{baseName(shoot.path)}</span>
                <span className={styles.facts}>{facts(shoot)}</span>
            </button>
            {state && (
                <div className={styles.trouble} role="status">
                    <p>{TROUBLE[state]}</p>
                    {state === 'missing' && (
                        <Button size="small" onClick={onRemove}>Remove from list</Button>
                    )}
                </div>
            )}
        </li>
    );
}

/** What the window shows while no folder is open. */
export function Welcome({ onOpenDir, onChooseFolder, onOpenDevice, onOpenCloud }: WelcomeProps) {
    const { shoots, states, choose, remove } = useRecentShoots(onOpenDir);
    return (
        <div className={styles.welcome}>
            <section className={styles.drop} aria-labelledby="welcome-title">
                <Logo size={56} />
                <h1 id="welcome-title" className={styles.title}>Drop a folder of photos here</h1>
                <div className={styles.sources}>
                    <Button kind="primary" icon={<FolderOpen {...icon} />} onClick={onChooseFolder}>Open Folder</Button>
                    {onOpenDevice && (
                        <Button icon={<Smartphone {...icon} />} onClick={onOpenDevice}>From a camera or phone</Button>
                    )}
                    <Button icon={<Cloud {...icon} />} onClick={onOpenCloud}>From the cloud</Button>
                </div>
            </section>
            {shoots.length > 0 && (
                <section aria-labelledby="welcome-recent">
                    <h2 id="welcome-recent" className={styles.heading}>Recent shoots</h2>
                    <ul className={styles.cards}>
                        {shoots.map(shoot => (
                            <Card
                                key={shoot.path}
                                shoot={shoot}
                                state={states[shoot.path]}
                                onChoose={() => void choose(shoot.path)}
                                onRemove={() => void remove(shoot.path)}
                            />
                        ))}
                    </ul>
                </section>
            )}
        </div>
    );
}
