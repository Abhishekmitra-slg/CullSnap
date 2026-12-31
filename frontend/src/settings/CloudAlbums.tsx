import { useCallback, useEffect, useState } from 'react';
import { Trash2 } from 'lucide-react';
import { ClearAllCache, DeleteCachedAlbum, GetCacheStats, ListCachedAlbums } from '../../wailsjs/go/app/App';
import { AlertDialog } from '../ui/AlertDialog/AlertDialog';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { formatBytes } from './fields';
import { messageOf } from './useSettings';
import styles from './settings.module.css';

type Stats = Awaited<ReturnType<typeof GetCacheStats>>;
type Album = Awaited<ReturnType<typeof ListCachedAlbums>>[number];

const PROVIDERS: Record<string, string> = { icloud: 'iCloud Photos', google_drive: 'Google Drive' };

function ago(date: unknown): string {
    const then = new Date(String(date)).getTime();
    if (Number.isNaN(then)) return 'unknown';
    const seconds = Math.floor((Date.now() - then) / 1000);
    if (seconds < 60) return 'just now';
    if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
    if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
    const days = Math.floor(seconds / 86400);
    if (days < 30) return days === 1 ? '1 day ago' : `${days} days ago`;
    return `${Math.floor(days / 30)}mo ago`;
}

/** The copies of cloud albums on this computer, which can be removed. */
export function CloudAlbums() {
    const [stats, setStats] = useState<Stats | null>(null);
    const [albums, setAlbums] = useState<Album[]>([]);
    const [asked, setAsked] = useState<{ album?: Album } | null>(null);
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);

    const load = useCallback(() => Promise.all([GetCacheStats(), ListCachedAlbums()]).then(([found, list]) => {
        setStats(found);
        setAlbums(list ?? []);
    }).catch(e => {
        console.error('[settings] failed to load the cloud cache:', e);
        setProblem(messageOf(e));
    }), []);
    useEffect(() => { void load(); }, [load]);

    const remove = async (album?: Album) => {
        setAsked(null);
        setBusy(true);
        setProblem(null);
        try {
            await (album ? DeleteCachedAlbum(album.providerID, album.albumID) : ClearAllCache());
        } catch (e) {
            console.error('[settings] failed to remove cached albums:', e);
            setProblem(messageOf(e));
        }
        await load();
        setBusy(false);
    };

    return (
        <div className={styles.block}>
            {stats && (
                <div className={styles.muted}>
                    {formatBytes(stats.totalBytes)} of {formatBytes(stats.limitBytes)} used, {stats.albumCount} {stats.albumCount === 1 ? 'album' : 'albums'}
                </div>
            )}
            {albums.map(album => (
                <div key={`${album.providerID}-${album.albumID}`} className={styles.item}>
                    <span>
                        {album.albumTitle}
                        <span className={styles.muted}>
                            {' · '}{PROVIDERS[album.providerID] ?? album.providerID} · {formatBytes(album.sizeBytes)}, {album.fileCount} files · Synced {ago(album.syncedAt)}
                        </span>
                    </span>
                    <IconButton label={`Remove cached files of ${album.albumTitle}`} icon={<Trash2 size={14} strokeWidth={1.5} />}
                        onClick={() => setAsked({ album })} />
                </div>
            ))}
            {stats && albums.length === 0 && <div className={styles.muted}>No cached albums</div>}
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
            {albums.length > 0 && (
                <div className={styles.buttons}>
                    <Button size="small" busy={busy} onClick={() => setAsked({})}>Clear all cache</Button>
                </div>
            )}
            {asked && (
                <AlertDialog
                    danger
                    title={asked.album ? `Remove the cached files of “${asked.album.albumTitle}”?` : 'Clear all cached cloud albums?'}
                    description="The copies on this computer are deleted. The photos stay in your cloud account and can be downloaded again."
                    confirmLabel={asked.album ? 'Remove' : 'Clear all'}
                    onConfirm={() => void remove(asked.album)}
                    onClose={() => setAsked(null)}
                />
            )}
        </div>
    );
}
