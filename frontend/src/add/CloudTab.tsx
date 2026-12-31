import { LogOut, RefreshCw } from 'lucide-react';
import type { cloudsource } from '../../wailsjs/go/models';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { CloudAlbums } from './CloudAlbums';
import { PermissionHelp } from './PermissionHelp';
import { useCloud } from './useCloud';
import styles from './add.module.css';

interface CloudTabProps {
    /** A download is running, so no second one can start. */
    downloading: boolean;
    onDownload: (providerID: string, albumID: string, albumTitle: string) => void;
}

function Provider({ provider, current, connecting, onBrowse, onConnect, onDisconnect }: {
    provider: cloudsource.CloudSourceStatus;
    current: boolean;
    connecting: boolean;
    onBrowse: () => void;
    onConnect: () => void;
    onDisconnect: () => void;
}) {
    return (
        <li className={styles.row} aria-current={current ? 'true' : undefined}>
            <span className={styles.what}>
                <strong>{provider.displayName}</strong>
                {!provider.isAvailable && <span className={styles.note}>Not available on this system</span>}
            </span>
            {provider.isConnected ? (
                <>
                    <Button size="small" onClick={onBrowse}>Browse</Button>
                    <IconButton label={`Disconnect ${provider.displayName}`} icon={<LogOut size={14} />} onClick={onDisconnect} />
                </>
            ) : (
                <Button size="small" kind="primary" busy={connecting} disabled={!provider.isAvailable} onClick={onConnect}>
                    Connect
                </Button>
            )}
        </li>
    );
}

/** Downloading an album from a cloud. */
export function CloudTab({ downloading, onDownload }: CloudTabProps) {
    const cloud = useCloud();
    const chosen = cloud.providers?.find(p => p.providerID === cloud.selected && p.isConnected);
    return (
        <div className={styles.tab}>
            <p className={styles.note}>
                A cloud album is copied to this computer. You can remove the copy again in Settings, and the album in the
                cloud stays as it is.
            </p>
            {cloud.permissionDenied && <PermissionHelp onRetry={() => cloud.browse(cloud.selected)} />}
            {cloud.problem && <p role="alert" className={styles.error}>{cloud.problem}</p>}
            <div className={styles.head}>
                <h3 className={styles.heading}>Sources</h3>
                <IconButton label="Load the sources again" icon={<RefreshCw size={14} />} onClick={cloud.loadProviders} />
            </div>
            {cloud.providers === null && <p className={styles.note}>Loading sources…</p>}
            {cloud.providers?.length === 0 && <p className={styles.note}>No cloud sources available</p>}
            <ul className={styles.list}>
                {cloud.providers?.map(provider => (
                    <Provider
                        key={provider.providerID}
                        provider={provider}
                        current={provider.providerID === cloud.selected}
                        connecting={cloud.connecting === provider.providerID}
                        onBrowse={() => cloud.browse(provider.providerID)}
                        onConnect={() => cloud.connect(provider.providerID)}
                        onDisconnect={() => cloud.disconnect(provider.providerID)}
                    />
                ))}
            </ul>
            {chosen && (
                <CloudAlbums
                    provider={chosen.displayName}
                    albums={cloud.albums}
                    downloading={downloading}
                    onRefresh={() => cloud.browse(chosen.providerID)}
                    onDownload={album => onDownload(chosen.providerID, album.id, album.title)}
                />
            )}
        </div>
    );
}
