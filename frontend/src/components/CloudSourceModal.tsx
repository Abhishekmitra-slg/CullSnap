import { useState, useEffect, useRef } from 'react';
import { X, Cloud, RefreshCw, FolderDown, LogOut, Loader, Check, AlertTriangle, XCircle, ChevronDown, ChevronRight } from 'lucide-react';
import {
    GetCloudSources,
    AuthenticateCloudSource,
    DisconnectCloudSource,
    ListCloudAlbums,
    MirrorCloudAlbum,
    CancelMirror,
} from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';

interface CloudSourceModalProps {
    onClose: () => void;
    onLoadDir: (dir: string) => void;
}

interface CloudProvider {
    providerID: string;
    displayName: string;
    isAvailable: boolean;
    isConnected: boolean;
}

interface CloudAlbum {
    id: string;
    title: string;
    mediaCount: number;
    coverUrl?: string;
}

interface MirrorProgress {
    downloaded: number;
    total: number;
    albumID: string;
    currentFile: string;
    startTime: number;
    phase: string;
}

interface MirrorResultData {
    provider: string;
    albumID: string;
    albumTitle: string;
    path: string;
    succeeded: number;
    skipped: number;
    failed: number;
    total: number;
    errors: Array<{ filename: string; mediaID: string; reason: string }>;
}

export function CloudSourceModal({ onClose, onLoadDir }: CloudSourceModalProps) {
    const [providers, setProviders] = useState<CloudProvider[]>([]);
    const [selectedProvider, setSelectedProvider] = useState<string | null>(null);
    const [albums, setAlbums] = useState<CloudAlbum[]>([]);
    const [loadingProviders, setLoadingProviders] = useState(true);
    const [loadingAlbums, setLoadingAlbums] = useState(false);
    const [authenticating, setAuthenticating] = useState<string | null>(null);
    const [mirroring, setMirroring] = useState<string | null>(null);
    const [mirrorProgress, setMirrorProgress] = useState<MirrorProgress | null>(null);
    const [mirrorResult, setMirrorResult] = useState<MirrorResultData | null>(null);
    const [errorsExpanded, setErrorsExpanded] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [permissionDenied, setPermissionDenied] = useState(false);
    const mountedRef = useRef(true);

    useEffect(() => {
        mountedRef.current = true;
        return () => { mountedRef.current = false; };
    }, []);

    // Load providers on mount
    useEffect(() => {
        loadProviders();
    }, []);

    // Listen for cloud events
    const authHandler = (data: any) => {
        if (!mountedRef.current) return;
        console.log('[cloud] auth complete:', data);
        setAuthenticating(null);
        loadProviders();
        if (data?.providerID) {
            setSelectedProvider(data.providerID);
            loadAlbums(data.providerID);
        }
    };

    const progressHandler = (data: any) => {
        if (!mountedRef.current) return;
        setMirrorProgress(prev => ({
            downloaded: data.downloaded || 0,
            total: data.total || 0,
            albumID: data.albumID || '',
            currentFile: data.currentFile || '',
            phase: data.phase || '',
            startTime: (data.downloaded > 0 && !prev?.startTime) ? Date.now() : (prev?.startTime || 0),
        }));
    };

    const completeHandler = (data: any) => {
        if (!mountedRef.current) return;
        console.log('[cloud] download complete:', data);
        setMirroring(null);
        setMirrorProgress(null);
        if (data?.path) {
            onLoadDir(data.path);
            onClose();
        }
    };

    const resultHandler = (data: MirrorResultData) => {
        if (!mountedRef.current) return;
        console.log('[cloud] download result:', data);
        setMirroring(null);
        setMirrorProgress(null);
        setMirrorResult(data);
        if (data.path) {
            onLoadDir(data.path);
        }
    };

    useBackendEvent('cloud-auth-complete', authHandler);
    useBackendEvent('cloud-download-progress', progressHandler);
    useBackendEvent('cloud-download-complete', completeHandler);
    useBackendEvent('cloud-download-result', resultHandler);

    const isPermissionDeniedError = (e: unknown): boolean => {
        return String(e).includes('PERMISSION_DENIED:');
    };

    const loadProviders = async () => {
        setLoadingProviders(true);
        setError(null);
        try {
            const sources = await GetCloudSources();
            if (!mountedRef.current) return;
            setProviders(sources || []);
        } catch (e) {
            console.error('[cloud] failed to load providers:', e);
            if (mountedRef.current) setError(`Failed to load cloud sources: ${e}`);
        } finally {
            if (mountedRef.current) setLoadingProviders(false);
        }
    };

    const loadAlbums = async (providerID: string) => {
        setLoadingAlbums(true);
        setAlbums([]);
        setError(null);
        setPermissionDenied(false);
        try {
            const result = await ListCloudAlbums(providerID);
            if (!mountedRef.current) return;
            setAlbums(result || []);
        } catch (e) {
            console.error('[cloud] failed to load albums:', e);
            if (mountedRef.current) {
                if (isPermissionDeniedError(e)) {
                    setPermissionDenied(true);
                } else {
                    setError(`Failed to load albums: ${e}`);
                }
            }
        } finally {
            if (mountedRef.current) setLoadingAlbums(false);
        }
    };

    const handleConnect = async (providerID: string) => {
        setAuthenticating(providerID);
        setError(null);
        try {
            await AuthenticateCloudSource(providerID);
        } catch (e) {
            console.error('[cloud] auth failed:', e);
            if (mountedRef.current) {
                setAuthenticating(null);
                setError(`Authentication failed: ${e}`);
            }
        }
    };

    const handleDisconnect = async (providerID: string) => {
        setError(null);
        try {
            await DisconnectCloudSource(providerID);
            if (!mountedRef.current) return;
            if (selectedProvider === providerID) {
                setSelectedProvider(null);
                setAlbums([]);
            }
            loadProviders();
        } catch (e) {
            console.error('[cloud] disconnect failed:', e);
            if (mountedRef.current) setError(`Disconnect failed: ${e}`);
        }
    };

    const handleSelectProvider = (providerID: string) => {
        setSelectedProvider(providerID);
        loadAlbums(providerID);
    };

    const handleMirror = async (albumID: string, albumTitle: string) => {
        if (!selectedProvider) return;
        setMirroring(albumID);
        setMirrorProgress(null);
        setMirrorResult(null);
        setError(null);
        try {
            const localPath = await MirrorCloudAlbum(selectedProvider, albumID, albumTitle);
            if (!mountedRef.current) return;
            // If the backend returns the path directly (no event-based flow)
            if (localPath) {
                setMirroring(null);
                setMirrorProgress(null);
                onLoadDir(localPath);
                onClose();
            }
        } catch (e) {
            console.error('[cloud] mirror failed:', e);
            if (mountedRef.current) {
                setMirroring(null);
                setMirrorProgress(null);
                if (isPermissionDeniedError(e)) {
                    setPermissionDenied(true);
                } else {
                    setError(`Mirror failed: ${e}`);
                }
            }
        }
    };

    const handleCancelMirror = async () => {
        if (!selectedProvider || !mirroring) return;
        try {
            await CancelMirror(selectedProvider, mirroring);
        } catch (e) {
            console.error('[cloud] cancel mirror failed:', e);
        }
        if (mountedRef.current) {
            setMirroring(null);
            setMirrorProgress(null);
        }
    };

    const selectedProviderObj = providers.find(p => p.providerID === selectedProvider);

    return (
        <div className="settings-overlay" onClick={onClose}>
            <div className="settings-modal glass-panel" role="dialog" aria-modal="true" aria-label="Cloud sources" onClick={e => e.stopPropagation()} style={{ maxWidth: 560 }}>
                <div className="settings-header">
                    <h2 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                        <Cloud size={20} />
                        Cloud Albums
                    </h2>
                    <button className="btn icon-btn" onClick={onClose}><X size={16} /></button>
                </div>

                {permissionDenied && (
                    <div style={{
                        padding: '12px 14px',
                        marginBottom: 12,
                        background: 'var(--color-surface)',
                        border: '1px solid var(--color-star)',
                        borderRadius: 8,
                        fontSize: 'var(--font-13)',
                        color: 'var(--text-primary)',
                    }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 10 }}>
                            <AlertTriangle size={16} style={{ color: 'var(--color-star)', flexShrink: 0 }} />
                            <span style={{ fontWeight: 600, color: 'var(--color-star)' }}>Automation permission required</span>
                        </div>
                        <div style={{ color: 'var(--text-secondary)', marginBottom: 10, lineHeight: 1.5 }}>
                            CullSnap needs permission to control Photos.app. Grant access in System Settings:
                        </div>
                        <ol style={{
                            margin: '0 0 10px 0',
                            paddingLeft: 20,
                            color: 'var(--text-secondary)',
                            lineHeight: 1.8,
                            fontSize: 'var(--font-13)',
                        }}>
                            <li>Open <strong style={{ color: 'var(--text-primary)' }}>System Settings</strong></li>
                            <li>Go to <strong style={{ color: 'var(--text-primary)' }}>Privacy &amp; Security → Automation</strong></li>
                            <li>Find <strong style={{ color: 'var(--text-primary)' }}>CullSnap</strong> and enable the toggle next to <strong style={{ color: 'var(--text-primary)' }}>Photos</strong></li>
                            <li>Return here and try again</li>
                        </ol>
                        <button
                            className="btn"
                            style={{ fontSize: 'var(--font-12)', padding: '4px 10px' }}
                            onClick={() => {
                                setPermissionDenied(false);
                                if (selectedProvider) loadAlbums(selectedProvider);
                            }}
                        >
                            Try Again
                        </button>
                    </div>
                )}

                {error && (
                    <div style={{
                        padding: '8px 12px',
                        marginBottom: 12,
                        background: 'var(--color-surface)',
                        border: '1px solid var(--color-reject)',
                        borderRadius: 8,
                        fontSize: 'var(--font-13)',
                        color: 'var(--color-reject)',
                    }}>
                        {error}
                    </div>
                )}

                {/* Mirror progress overlay */}
                {mirroring && (
                    <div style={{
                        padding: '20px',
                        display: 'flex',
                        flexDirection: 'column',
                        alignItems: 'center',
                        gap: 12,
                    }}>
                        <Loader size={24} className="spin" style={{ color: 'var(--accent)' }} />
                        <div style={{ fontSize: 'var(--font-15)', fontWeight: 600, color: 'var(--text-primary)' }}>
                            {mirrorProgress && mirrorProgress.currentFile
                                ? `Exporting ${mirrorProgress.currentFile}`
                                : (mirrorProgress?.phase || 'Preparing export...')}
                        </div>
                        {mirrorProgress && mirrorProgress.total > 0 && (() => {
                            const pct = Math.min(100, (mirrorProgress.downloaded / mirrorProgress.total) * 100);
                            const elapsed = (Date.now() - mirrorProgress.startTime) / 1000;
                            const perFile = mirrorProgress.downloaded > 0 ? elapsed / mirrorProgress.downloaded : 0;
                            const remaining = Math.ceil(perFile * (mirrorProgress.total - mirrorProgress.downloaded));
                            const eta = mirrorProgress.downloaded > 0 && remaining > 0
                                ? remaining < 60 ? `~${remaining}s remaining` : `~${Math.ceil(remaining / 60)}m remaining`
                                : '';
                            return (
                                <>
                                    <div className="progress-bar-container-large">
                                        <div className="progress-bar-fill-large" style={{
                                            width: `${pct}%`,
                                            transition: 'width 0.3s ease-out',
                                        }} />
                                    </div>
                                    <div style={{ fontSize: 'var(--font-13)', color: 'var(--text-secondary)', textAlign: 'center' }}>
                                        {mirrorProgress.downloaded} / {mirrorProgress.total} files ({Math.round(pct)}%)
                                    </div>
                                    {eta && (
                                        <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', opacity: 0.7 }}>
                                            {eta}
                                        </div>
                                    )}
                                </>
                            );
                        })()}
                        <button
                            className="btn btn-danger"
                            style={{ marginTop: 8 }}
                            onClick={handleCancelMirror}
                        >
                            Cancel
                        </button>
                    </div>
                )}

                {/* Provider list */}
                {!mirroring && !mirrorResult && (
                    <section className="settings-section">
                        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                            <h3>Sources</h3>
                            <button
                                className="btn icon-btn"
                                onClick={loadProviders}
                                title="Refresh providers"
                                style={{ padding: 4 }}
                            >
                                <RefreshCw size={14} />
                            </button>
                        </div>

                        {loadingProviders ? (
                            <div style={{ padding: '12px 0', textAlign: 'center', color: 'var(--text-secondary)', fontSize: 'var(--font-13)' }}>
                                Loading sources...
                            </div>
                        ) : providers.length === 0 ? (
                            <div style={{ padding: '12px 0', textAlign: 'center', color: 'var(--text-muted)', fontSize: 'var(--font-13)' }}>
                                No cloud sources available
                            </div>
                        ) : (
                            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                                {providers.map(provider => (
                                    <div
                                        key={provider.providerID}
                                        style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            justifyContent: 'space-between',
                                            padding: '10px 12px',
                                            borderRadius: 8,
                                            background: selectedProvider === provider.providerID
                                                ? 'var(--color-press)'
                                                : 'var(--color-hover)',
                                            border: selectedProvider === provider.providerID
                                                ? '1px solid var(--color-primary)'
                                                : '1px solid transparent',
                                            cursor: provider.isConnected ? 'pointer' : 'default',
                                            transition: 'background 0.2s, border 0.2s',
                                        }}
                                        onClick={() => provider.isConnected && handleSelectProvider(provider.providerID)}
                                    >
                                        <div>
                                            <div style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--text-primary)' }}>
                                                {provider.displayName}
                                            </div>
                                            {!provider.isAvailable && (
                                                <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', marginTop: 2 }}>
                                                    Not available on this platform
                                                </div>
                                            )}
                                        </div>
                                        <div style={{ display: 'flex', gap: 6 }}>
                                            {provider.isConnected ? (
                                                <>
                                                    <button
                                                        className="btn"
                                                        style={{ fontSize: 'var(--font-12)', padding: '4px 10px' }}
                                                        onClick={(e) => { e.stopPropagation(); handleSelectProvider(provider.providerID); }}
                                                    >
                                                        Browse
                                                    </button>
                                                    <button
                                                        className="btn"
                                                        style={{ fontSize: 'var(--font-12)', padding: '4px 8px' }}
                                                        onClick={(e) => { e.stopPropagation(); handleDisconnect(provider.providerID); }}
                                                        title="Disconnect"
                                                    >
                                                        <LogOut size={12} />
                                                    </button>
                                                </>
                                            ) : (
                                                <button
                                                    className="btn btn-gradient"
                                                    style={{ fontSize: 'var(--font-12)', padding: '4px 12px' }}
                                                    onClick={(e) => { e.stopPropagation(); handleConnect(provider.providerID); }}
                                                    disabled={authenticating === provider.providerID}
                                                >
                                                    {authenticating === provider.providerID ? 'Connecting...' : 'Connect'}
                                                </button>
                                            )}
                                        </div>
                                    </div>
                                ))}
                            </div>
                        )}
                    </section>
                )}

                {/* Album list */}
                {!mirroring && !mirrorResult && selectedProviderObj?.isConnected && (
                    <section className="settings-section">
                        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                            <h3>Albums — {selectedProviderObj.displayName}</h3>
                            <button
                                className="btn icon-btn"
                                onClick={() => selectedProvider && loadAlbums(selectedProvider)}
                                title="Refresh albums"
                                style={{ padding: 4 }}
                            >
                                <RefreshCw size={14} />
                            </button>
                        </div>

                        {loadingAlbums ? (
                            <div style={{ padding: '12px 0', textAlign: 'center', color: 'var(--text-secondary)', fontSize: 'var(--font-13)' }}>
                                Loading albums...
                            </div>
                        ) : albums.length === 0 ? (
                            <div style={{ padding: '12px 0', textAlign: 'center', color: 'var(--text-muted)', fontSize: 'var(--font-13)' }}>
                                No albums found
                            </div>
                        ) : (
                            <div style={{
                                display: 'flex',
                                flexDirection: 'column',
                                gap: 6,
                                maxHeight: 300,
                                overflowY: 'auto',
                            }}>
                                {albums.map(album => (
                                    <div
                                        key={album.id}
                                        style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            justifyContent: 'space-between',
                                            padding: '8px 12px',
                                            borderRadius: 8,
                                            background: 'var(--color-hover)',
                                        }}
                                    >
                                        <div>
                                            <div style={{ fontWeight: 500, fontSize: 'var(--font-13)', color: 'var(--text-primary)' }}>
                                                {album.title}
                                            </div>
                                            <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', marginTop: 2 }}>
                                                {album.mediaCount > 0 ? `${album.mediaCount} item${album.mediaCount !== 1 ? 's' : ''}` : 'Album'}
                                            </div>
                                        </div>
                                        <button
                                            className="btn btn-gradient"
                                            style={{ fontSize: 'var(--font-12)', padding: '4px 12px', display: 'flex', alignItems: 'center', gap: 4 }}
                                            onClick={() => handleMirror(album.id, album.title)}
                                        >
                                            <FolderDown size={12} />
                                            Mirror & Open
                                        </button>
                                    </div>
                                ))}
                            </div>
                        )}
                    </section>
                )}
                {/* Mirror result panel */}
                {mirrorResult && (() => {
                    const { albumTitle, succeeded, failed, total, errors, path } = mirrorResult;
                    const isFullSuccess = failed === 0;
                    const isTotalFailure = succeeded === 0 && failed > 0;
                    const isPartial = !isFullSuccess && !isTotalFailure;

                    // Group errors by reason
                    const reasonCounts: Record<string, number> = {};
                    for (const e of errors) {
                        reasonCounts[e.reason] = (reasonCounts[e.reason] || 0) + 1;
                    }
                    const topReason = Object.entries(reasonCounts).sort((a, b) => b[1] - a[1])[0]?.[0] ?? '';

                    const getActionableHint = (reason: string): string | null => {
                        if (reason === 'not_local' || reason === 'exported_0_files') {
                            return 'Open Photos.app > Settings > iCloud > select "Download Originals to this Mac", then try again.';
                        }
                        if (reason === 'timeout') {
                            return 'Some photos took too long to export. Try again — previously failed files will be retried automatically.';
                        }
                        return null;
                    };

                    const hint = getActionableHint(topReason);

                    const bannerBg = isFullSuccess
                        ? 'var(--color-surface)'
                        : isPartial
                            ? 'var(--color-surface)'
                            : 'var(--color-surface)';
                    const bannerBorder = isFullSuccess
                        ? '1px solid var(--color-text-2)'
                        : isPartial
                            ? '1px solid var(--color-star)'
                            : '1px solid var(--color-reject)';
                    const bannerColor = isFullSuccess ? 'var(--color-text-2)' : isPartial ? 'var(--color-star)' : 'var(--color-reject)';
                    const BannerIcon = isFullSuccess ? Check : isPartial ? AlertTriangle : XCircle;

                    const COLLAPSE_THRESHOLD = 10;
                    const visibleErrors = errorsExpanded ? errors : errors.slice(0, COLLAPSE_THRESHOLD);
                    const hiddenCount = errors.length - COLLAPSE_THRESHOLD;

                    return (
                        <section className="settings-section">
                            {/* Banner */}
                            <div style={{
                                display: 'flex',
                                alignItems: 'center',
                                gap: 10,
                                padding: '12px 14px',
                                borderRadius: 8,
                                background: bannerBg,
                                border: bannerBorder,
                                marginBottom: 14,
                            }}>
                                <BannerIcon size={18} style={{ color: bannerColor, flexShrink: 0 }} />
                                <div>
                                    {isFullSuccess && (
                                        <div style={{ fontWeight: 600, fontSize: 'var(--font-15)', color: bannerColor }}>
                                            Import complete
                                        </div>
                                    )}
                                    {isPartial && (
                                        <div style={{ fontWeight: 600, fontSize: 'var(--font-15)', color: bannerColor }}>
                                            Partial import
                                        </div>
                                    )}
                                    {isTotalFailure && (
                                        <div style={{ fontWeight: 600, fontSize: 'var(--font-15)', color: bannerColor }}>
                                            Import failed
                                        </div>
                                    )}
                                    <div style={{ fontSize: 'var(--font-13)', color: 'var(--text-secondary)', marginTop: 2 }}>
                                        {isFullSuccess && `Imported ${succeeded} photo${succeeded !== 1 ? 's' : ''} from "${albumTitle}"`}
                                        {isPartial && `Imported ${succeeded} of ${total} photos from "${albumTitle}" — ${failed} failed`}
                                        {isTotalFailure && `All ${failed} photo${failed !== 1 ? 's' : ''} failed to import from "${albumTitle}"`}
                                    </div>
                                </div>
                            </div>

                            {/* Error summary (partial or total failure) */}
                            {!isFullSuccess && errors.length > 0 && (
                                <div style={{ marginBottom: 14 }}>
                                    {/* Reason summary */}
                                    {Object.entries(reasonCounts).length > 0 && (
                                        <div style={{
                                            fontSize: 'var(--font-13)',
                                            color: 'var(--text-secondary)',
                                            marginBottom: 8,
                                        }}>
                                            {Object.entries(reasonCounts).map(([reason, count]) => (
                                                <div key={reason} style={{ marginBottom: 3 }}>
                                                    <span style={{ fontWeight: 500, color: 'var(--text-primary)' }}>{count}</span>
                                                    {' '}
                                                    {reason === 'exported_0_files' || reason === 'not_local'
                                                        ? 'not available locally (iCloud only)'
                                                        : reason === 'timeout'
                                                            ? 'timed out during export'
                                                            : reason === 'cancelled'
                                                                ? 'cancelled'
                                                                : `failed (${reason})`}
                                                </div>
                                            ))}
                                        </div>
                                    )}

                                    {/* Actionable hint */}
                                    {hint && (
                                        <div style={{
                                            padding: '8px 12px',
                                            borderRadius: 6,
                                            background: 'var(--color-hover)',
                                            border: '1px solid var(--color-line)',
                                            fontSize: 'var(--font-12)',
                                            color: 'var(--text-secondary)',
                                            marginBottom: 8,
                                        }}>
                                            {hint}
                                        </div>
                                    )}

                                    {isTotalFailure && (
                                        <div style={{
                                            padding: '8px 12px',
                                            borderRadius: 6,
                                            background: 'var(--color-hover)',
                                            border: '1px solid var(--color-line)',
                                            fontSize: 'var(--font-12)',
                                            color: 'var(--text-secondary)',
                                            marginBottom: 8,
                                        }}>
                                            Try restarting Photos.app and trying again. If the album is large, consider importing a smaller selection first.
                                        </div>
                                    )}

                                    {/* Collapsible error list */}
                                    <div>
                                        <button
                                            className="btn icon-btn"
                                            style={{ fontSize: 'var(--font-12)', padding: '3px 8px', gap: 4, display: 'flex', alignItems: 'center', marginBottom: 4 }}
                                            onClick={() => setErrorsExpanded(prev => !prev)}
                                        >
                                            {errorsExpanded ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                                            {errorsExpanded ? 'Hide failed files' : `Show ${errors.length} failed file${errors.length !== 1 ? 's' : ''}`}
                                        </button>
                                        {errorsExpanded && (
                                            <div style={{
                                                maxHeight: 160,
                                                overflowY: 'auto',
                                                display: 'flex',
                                                flexDirection: 'column',
                                                gap: 3,
                                            }}>
                                                {visibleErrors.map((e, i) => (
                                                    <div key={i} style={{
                                                        display: 'flex',
                                                        justifyContent: 'space-between',
                                                        alignItems: 'center',
                                                        padding: '4px 8px',
                                                        borderRadius: 4,
                                                        background: 'var(--color-surface)',
                                                        fontSize: 'var(--font-12)',
                                                        color: 'var(--text-secondary)',
                                                    }}>
                                                        <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', maxWidth: '70%' }}>
                                                            {e.filename}
                                                        </span>
                                                        <span style={{ color: 'var(--text-muted)', flexShrink: 0, marginLeft: 8 }}>
                                                            {e.reason}
                                                        </span>
                                                    </div>
                                                ))}
                                                {!errorsExpanded && hiddenCount > 0 && (
                                                    <button
                                                        className="btn icon-btn"
                                                        style={{ fontSize: 'var(--font-12)', padding: '3px 8px', alignSelf: 'flex-start' }}
                                                        onClick={() => setErrorsExpanded(true)}
                                                    >
                                                        Show {hiddenCount} more...
                                                    </button>
                                                )}
                                            </div>
                                        )}
                                    </div>
                                </div>
                            )}

                            {/* Action buttons */}
                            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                                <button
                                    className="btn"
                                    style={{ fontSize: 'var(--font-13)', padding: '5px 12px' }}
                                    onClick={() => {
                                        setMirrorResult(null);
                                        setErrorsExpanded(false);
                                    }}
                                >
                                    Back to Albums
                                </button>
                                {!isFullSuccess && mirrorResult.albumID && (
                                    <button
                                        className="btn"
                                        style={{ fontSize: 'var(--font-13)', padding: '5px 12px' }}
                                        onClick={() => {
                                            const { albumID, albumTitle: title } = mirrorResult;
                                            setMirrorResult(null);
                                            setErrorsExpanded(false);
                                            handleMirror(albumID, title);
                                        }}
                                    >
                                        Try Again
                                    </button>
                                )}
                                {path && (isFullSuccess || isPartial) && (
                                    <button
                                        className="btn btn-gradient"
                                        style={{ fontSize: 'var(--font-13)', padding: '5px 12px' }}
                                        onClick={onClose}
                                    >
                                        {isFullSuccess ? 'Open' : 'Open Imported Photos'}
                                    </button>
                                )}
                            </div>
                        </section>
                    );
                })()}
            </div>
        </div>
    );
}
