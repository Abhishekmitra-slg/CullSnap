import { RefreshCw } from 'lucide-react';
import type { cloudsource } from '../../wailsjs/go/models';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import styles from './add.module.css';

interface CloudAlbumsProps {
    provider: string;
    /** null while they are loading. */
    albums: cloudsource.Album[] | null;
    downloading: boolean;
    onRefresh: () => void;
    onDownload: (album: cloudsource.Album) => void;
}

/** The albums of one cloud source. */
export function CloudAlbums({ provider, albums, downloading, onRefresh, onDownload }: CloudAlbumsProps) {
    return (
        <>
            <div className={styles.head}>
                <h3 className={styles.heading}>Albums in {provider}</h3>
                <IconButton label="Load the albums again" icon={<RefreshCw size={14} />} onClick={onRefresh} />
            </div>
            {albums === null && <p className={styles.note}>Loading albums…</p>}
            {albums?.length === 0 && <p className={styles.note}>No albums found</p>}
            {downloading && <p role="status" className={styles.note}>A download is running. Activity shows it.</p>}
            <ul className={styles.list}>
                {albums?.map(album => (
                    <li key={album.id} className={styles.row}>
                        <span className={styles.what}>
                            <strong>{album.title}</strong>
                            <span className={styles.note}>
                                {album.mediaCount > 0 ? `${album.mediaCount} ${album.mediaCount === 1 ? 'item' : 'items'}` : 'Album'}
                            </span>
                        </span>
                        <Button size="small" disabled={downloading} aria-label={`Download ${album.title}`} onClick={() => onDownload(album)}>
                            Download
                        </Button>
                    </li>
                ))}
            </ul>
        </>
    );
}
