import { useState, useEffect } from 'react';
import { X, RotateCcw, Cloud, Trash2, Smartphone, FolderOpen, Check, AlertTriangle } from 'lucide-react';
import { GetAppConfig, SaveAppConfig, ResetAppConfig, GetCacheStats, ListCachedAlbums, DeleteCachedAlbum, ClearAllCache, OpenLog, GetImportsStatus, ChooseImportsFolder, UseDefaultImportsFolder, OpenFolderInFinder, GetAIWeights, SetAIWeights } from '../../wailsjs/go/app/App';
import { app } from '../../wailsjs/go/models';
import { Diagnostics } from './Diagnostics';
import { useModelCheck } from '../hooks/useModelCheck';
import { themeChoices, type ThemeChoice } from '../theme';
import { Select } from '../ui/Select/Select';

interface SettingsModalProps {
    onClose: () => void;
    theme: ThemeChoice;
    onOpenAbout: () => void;
    /** The theme applies and is saved at once, unlike the settings below. */
    onThemeChange: (theme: ThemeChoice) => void;
    setShowAIOnboarding?: (v: boolean) => void;
    aiOnboardingOpen?: boolean;
}

export function SettingsModal({ onClose, onOpenAbout, theme, onThemeChange, setShowAIOnboarding, aiOnboardingOpen }: SettingsModalProps) {
    const [config, setConfig] = useState<app.AppConfig | null>(null);
    const [saving, setSaving] = useState(false);
    const [mirrorStats, setMirrorStats] = useState<any>(null);
    const [clearingMirrors, setClearingMirrors] = useState(false);
    const [imports, setImports] = useState<app.ImportsStatus | null>(null);
    const [importsError, setImportsError] = useState<string | null>(null);
    const [changingImports, setChangingImports] = useState(false);
    const [cachedAlbums, setCachedAlbums] = useState<any[]>([]);
    const [deletingAlbum, setDeletingAlbum] = useState<string | null>(null);
    const [downloadingModels, setDownloadingModels] = useState(false);
    const [downloadResult, setDownloadResult] = useState<string | null>(null);
    const [weights, setWeights] = useState({ aesthetic: 0.30, sharpness: 0.20, face: 0.20, composition: 0.30 });
    const [saveError, setSaveError] = useState<string | null>(null);
    const [vlmStatus, setVlmStatus] = useState<any>(null);
    const [vlmError, setVlmError] = useState<string | null>(null);
    const [vlmLoading, setVlmLoading] = useState(false);
    const modelCheck = useModelCheck();
    const [customInstructions, setCustomInstructions] = useState('');
    const [confirmDeleteModel, setConfirmDeleteModel] = useState(false);
    const [deletingModel, setDeletingModel] = useState(false);
    const [aiStorage, setAiStorage] = useState<any>(null);
    const [confirmClearAIData, setConfirmClearAIData] = useState(false);
    const [clearingAIData, setClearingAIData] = useState(false);

    useEffect(() => {
        GetAppConfig().then(cfg => {
            setConfig(cfg);
        }).catch(console.error);
        // Custom instructions live in the VLM-specific KV (not AppConfig) so the
        // value survives an AppConfig reset and so changes can flow into the VLM
        // manager without bouncing through SaveAppConfig.
        import('../../wailsjs/go/app/App').then((mod: any) => {
            if (typeof mod.GetVLMCustomInstructions === 'function') {
                mod.GetVLMCustomInstructions()
                    .then((v: string) => setCustomInstructions(v || ''))
                    .catch((e: any) => console.error('[settings] failed to load VLM custom instructions:', e));
            }
        }).catch(() => {});
        loadMirrorStats();
        loadImportsStatus();
        GetAIWeights().then(w => {
            if (w) {
                setWeights({
                    aesthetic: w.aesthetic ?? 0.30,
                    sharpness: w.sharpness ?? 0.20,
                    face: w.face ?? 0.20,
                    composition: w.composition ?? 0.30,
                });
            }
        }).catch(e => console.error('[settings] failed to load AI weights:', e));
    }, []);

    // Runs again when the model setup window closes, so its result shows here.
    useEffect(() => {
        if (aiOnboardingOpen) return;
        import('../../wailsjs/go/app/App').then((mod: any) => {
            if (typeof mod.GetVLMDetailedStatus === 'function') {
                mod.GetVLMDetailedStatus()
                    .then((s: any) => {
                        console.debug('[settings] VLM detailed status:', s);
                        setVlmStatus(s);
                    })
                    .catch((e: any) => console.error('[settings] failed to load VLM status:', e));
            } else if (typeof mod.GetVLMStatus === 'function') {
                mod.GetVLMStatus()
                    .then((s: any) => {
                        console.debug('[settings] VLM status (fallback):', s);
                        setVlmStatus(s);
                    })
                    .catch((e: any) => console.error('[settings] failed to load VLM status:', e));
            } else {
                console.debug('[settings] GetVLMDetailedStatus not available in this build');
            }
            if (typeof mod.GetAIStorageInfo === 'function') {
                mod.GetAIStorageInfo()
                    .then((info: any) => {
                        console.debug('[settings] AI storage info:', info);
                        setAiStorage(info);
                    })
                    .catch((e: any) => console.error('[settings] failed to load AI storage info:', e));
            }
        }).catch((e: any) => console.error('[settings] VLM import failed:', e));
    }, [aiOnboardingOpen]);

    const loadMirrorStats = async () => {
        try {
            const stats = await GetCacheStats();
            setMirrorStats(stats);
        } catch (e) {
            console.error('[settings] failed to load cache stats:', e);
        }
        try {
            const albums = await ListCachedAlbums();
            setCachedAlbums(albums || []);
        } catch (e) {
            console.error('[settings] failed to load cached albums:', e);
        }
    };

    const [confirmAction, setConfirmAction] = useState<{ message: string; action: () => void } | null>(null);

    const handleClearAllMirrors = () => {
        setConfirmAction({
            message: 'Clear all cached cloud albums? Files can be re-mirrored later.',
            action: async () => {
                setConfirmAction(null);
                setClearingMirrors(true);
                try {
                    await ClearAllCache();
                } catch (e) {
                    console.error('[settings] failed to clear cache:', e);
                }
                await loadMirrorStats();
                setClearingMirrors(false);
            },
        });
    };

    const handleDeleteAlbum = (providerID: string, albumID: string, title: string) => {
        setConfirmAction({
            message: `Remove cached files for "${title}"? You can re-mirror later.`,
            action: async () => {
                setConfirmAction(null);
                setDeletingAlbum(albumID);
                try {
                    await DeleteCachedAlbum(providerID, albumID);
                } catch (e) {
                    console.error('[settings] failed to delete album:', e);
                }
                await loadMirrorStats();
                setDeletingAlbum(null);
            },
        });
    };

    const relativeTime = (dateStr: string): string => {
        const now = Date.now();
        const then = new Date(dateStr).getTime();
        if (isNaN(then)) return 'unknown';
        const diffSec = Math.floor((now - then) / 1000);
        if (diffSec < 60) return 'just now';
        if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
        if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
        const days = Math.floor(diffSec / 86400);
        if (days === 1) return '1 day ago';
        if (days < 30) return `${days} days ago`;
        return `${Math.floor(days / 30)}mo ago`;
    };

    const loadImportsStatus = async () => {
        try {
            setImports(await GetImportsStatus());
        } catch (e) {
            console.error('[settings] failed to load the imports folder:', e);
            setImportsError(String(e));
        }
    };

    // The folder changes at once. SaveAppConfig ignores it, so Save plays no part.
    const changeImportsFolder = async (change: () => Promise<app.ImportsStatus>) => {
        setChangingImports(true);
        setImportsError(null);
        try {
            setImports(await change());
        } catch (e) {
            console.error('[settings] failed to change the imports folder:', e);
            setImportsError(String(e));
        } finally {
            setChangingImports(false);
        }
    };

    const formatBytes = (bytes: number): string => {
        if (!bytes || bytes === 0) return '0 B';
        const units = ['B', 'KB', 'MB', 'GB'];
        const i = Math.floor(Math.log(bytes) / Math.log(1024));
        return `${(bytes / Math.pow(1024, i)).toFixed(1)} ${units[i]}`;
    };

    const handleSave = async () => {
        if (!config) return;
        setSaving(true);
        setSaveError(null);
        try {
            await SaveAppConfig(config);
            // Normalize weights so they sum to 1.0 before saving
            const total = weights.aesthetic + weights.sharpness + weights.face + weights.composition;
            const normalized = total > 0
                ? {
                    aesthetic: weights.aesthetic / total,
                    sharpness: weights.sharpness / total,
                    face: weights.face / total,
                    composition: weights.composition / total,
                }
                : weights;
            await SetAIWeights(app.AIWeightsConfig.createFrom(normalized));
            onClose();
        } catch (e) {
            const msg = e instanceof Error ? e.message : String(e);
            console.error('Failed to save config:', msg);
            setSaveError(`Failed to save settings: ${msg}`);
        } finally {
            setSaving(false);
        }
    };

    const handleReset = async () => {
        try {
            const newConfig = await ResetAppConfig();
            setConfig(newConfig);
        } catch (e) {
            console.error('Failed to reset config:', e);
        }
    };

    if (!config) {
        return (
            <div className="settings-overlay">
                <div className="settings-modal glass-panel" role="dialog" aria-modal="true" aria-label="Settings">
                    <p style={{ color: 'var(--text-secondary)' }}>Loading...</p>
                </div>
            </div>
        );
    }

    return (
        <div className="settings-overlay" onClick={onClose}>
            <div className="settings-modal glass-panel" role="dialog" aria-modal="true" aria-label="Settings" onClick={e => e.stopPropagation()}>
                <div className="settings-header">
                    <h2>Settings</h2>
                    <button className="btn icon-btn" onClick={onClose}><X size={16} /></button>
                </div>

                {/* Inline confirmation dialog (window.confirm doesn't work in WKWebView) */}
                {confirmAction && (
                    <div style={{
                        background: 'var(--bg-panel)',
                        border: '1px solid var(--danger)',
                        borderRadius: 6,
                        padding: '12px 16px',
                        marginBottom: 12,
                        fontSize: 'var(--font-13)',
                    }}>
                        <div style={{ marginBottom: 10, color: 'var(--text-primary)' }}>{confirmAction.message}</div>
                        <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
                            <button className="btn outline" style={{ fontSize: 'var(--font-13)', padding: '4px 12px' }}
                                onClick={() => setConfirmAction(null)}>
                                Cancel
                            </button>
                            <button className="btn btn-danger" style={{ fontSize: 'var(--font-13)', padding: '4px 12px' }}
                                onClick={confirmAction.action}>
                                Confirm
                            </button>
                        </div>
                    </div>
                )}

                <section className="settings-section">
                    <h3>Appearance</h3>
                    <Select label="Theme" options={themeChoices} value={theme} onChange={onThemeChange} />
                </section>

                <section className="settings-section">
                    <h3>General</h3>
                    <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                        <button className="btn outline" type="button" onClick={onOpenAbout}>About CullSnap</button>
                        <button className="btn outline" type="button" onClick={() => void OpenLog()}>Open logs</button>
                    </div>
                </section>

                <section className="settings-section">
                    <h3>Star Ratings</h3>
                    <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontWeight: 600, fontSize: 'var(--font-13)' }}>
                        <input type="checkbox" checked={config.ratingsInXMP || false} aria-describedby="ratings-in-xmp-hint"
                            onChange={e => setConfig(app.AppConfig.createFrom({ ...config, ratingsInXMP: e.target.checked }))} />
                        Save star ratings beside the photos
                    </label>
                    <div id="ratings-in-xmp-hint" style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', marginTop: 4 }}>
                        Saved in .xmp files. Lightroom reads them for RAW photos. It ignores them for JPEG and HEIC,
                        where darktable and digiKam can use them. CullSnap never changes the photos themselves.
                    </div>
                </section>

                <section className="settings-section">
                    <h3>Updates</h3>
                    <label className="settings-label">
                        Auto-Update
                        <span className="settings-hint">(how CullSnap handles new versions)</span>
                        <select
                            value={config.autoUpdate}
                            onChange={e => setConfig(app.AppConfig.createFrom({ ...config, autoUpdate: e.target.value }))}
                            style={{
                                background: 'var(--color-hover)',
                                border: '1px solid var(--color-control-line)',
                                borderRadius: 6,
                                padding: '6px 12px',
                                color: 'var(--color-text)',
                                fontSize: 'var(--font-13)',
                                width: '100%',
                                marginTop: 4,
                            }}
                        >
                            <option value="off">Off</option>
                            <option value="notify">Notify Only</option>
                            <option value="auto">Auto-Update</option>
                        </select>
                    </label>
                    <div style={{ fontSize: 'var(--font-11)', color: 'var(--text-secondary)', lineHeight: 1.6, marginTop: 8, background: 'var(--color-base)', borderRadius: 6, padding: '8px 10px' }}>
                        <div><strong>Off</strong> — No update checks, no network calls</div>
                        <div><strong>Notify Only</strong> — Checks for updates, notifies when available</div>
                        <div><strong>Auto-Update</strong> — Downloads and applies updates automatically</div>
                    </div>
                    <div style={{ fontSize: 'var(--font-11)', color: 'var(--text-secondary)', marginTop: 6, fontStyle: 'italic' }}>
                        Changes take effect after restart.
                    </div>
                </section>

                {config.probe?.OS === 'darwin' && (
                    <section className="settings-section">
                        <h3>HEIC Decoder</h3>
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                            <div>
                                <div style={{ fontWeight: 600, fontSize: 'var(--font-13)' }}>Use native macOS HEIC decoder</div>
                                <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', marginTop: 2 }}>
                                    Uses sips for fast HEIC thumbnail generation
                                </div>
                            </div>
                            <label style={{ position: 'relative', display: 'inline-block', width: 40, height: 22, flexShrink: 0 }}>
                                <input
                                    type="checkbox"
                                    checked={config.useNativeSips}
                                    onChange={(e) => {
                                        const checked = e.target.checked;
                                        if (!checked) {
                                            setConfirmAction({
                                                message: 'Are you sure? FFmpeg HEIC decoding is 3-5x slower than the native macOS decoder. Thumbnail generation for HEIC photos will take significantly longer.',
                                                action: () => {
                                                    setConfirmAction(null);
                                                    setConfig(app.AppConfig.createFrom({ ...config, useNativeSips: false }));
                                                },
                                            });
                                            return;
                                        }
                                        setConfig(app.AppConfig.createFrom({ ...config, useNativeSips: true }));
                                    }}
                                    style={{ opacity: 0, width: 0, height: 0 }}
                                />
                                <span style={{
                                    position: 'absolute', cursor: 'pointer', top: 0, left: 0, right: 0, bottom: 0,
                                    backgroundColor: config.useNativeSips ? 'var(--color-primary)' : 'var(--color-control-line)',
                                    borderRadius: 11, transition: 'background-color 0.2s',
                                }} />
                                <span style={{
                                    position: 'absolute', content: '""', height: 18, width: 18,
                                    left: config.useNativeSips ? 20 : 2, top: 2,
                                    backgroundColor: config.useNativeSips ? 'var(--color-on-primary)' : 'var(--color-raised)',
                                    borderRadius: '50%', transition: 'left 0.2s, background-color 0.2s',
                                }} />
                            </label>
                        </div>
                        {!config.useNativeSips && (
                            <div style={{
                                marginTop: 12, padding: '8px 10px',
                                background: 'var(--color-surface)',
                                border: '1px solid var(--color-star)',
                                borderRadius: 8, fontSize: 'var(--font-12)', color: 'var(--color-star)',
                            }}>
                                <strong><AlertTriangle size={14} strokeWidth={1.5} aria-hidden="true" style={{ verticalAlign: 'middle', marginRight: 4 }} />Slower decoding active</strong> — HEIC photos will be decoded using FFmpeg,
                                which is 3-5x slower than the native macOS decoder.
                            </div>
                        )}
                    </section>
                )}

                <section className="settings-section">
                    <h3 style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                        <Cloud size={14} />
                        Cloud Storage
                    </h3>

                    {/* Usage bar */}
                    {mirrorStats && (
                        <div style={{ marginBottom: 12 }}>
                            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 'var(--font-13)', marginBottom: 4 }}>
                                <span>{formatBytes(mirrorStats.totalBytes || 0)} of {formatBytes(mirrorStats.limitBytes || 0)} used</span>
                                <span>{mirrorStats.albumCount || 0} album{(mirrorStats.albumCount || 0) !== 1 ? 's' : ''}</span>
                            </div>
                            <div className="progress-bar-container-large" style={{ width: '100%', maxWidth: 'none' }}>
                                <div className="progress-bar-fill-large" style={{
                                    width: `${Math.min(100, ((mirrorStats.totalBytes || 0) / (mirrorStats.limitBytes || 1)) * 100)}%`,
                                    background: ((mirrorStats.totalBytes || 0) / (mirrorStats.limitBytes || 1)) > 0.8
                                        ? 'var(--danger)' : 'var(--color-primary)',
                                    transition: 'width 0.3s ease',
                                }} />
                            </div>
                        </div>
                    )}

                    {/* Cache limit slider */}
                    {config && (
                        <div className="settings-info-grid" style={{ marginBottom: 12 }}>
                            <span>Cache Limit</span>
                            <span style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                                <input
                                    type="range"
                                    min={1}
                                    max={50}
                                    value={Math.round((config.maxCloudCacheMB || 10240) / 1024)}
                                    onChange={(e) => {
                                        const gb = parseInt(e.target.value);
                                        setConfig(app.AppConfig.createFrom({ ...config, maxCloudCacheMB: gb * 1024 }));
                                    }}
                                    onPointerUp={(e) => {
                                        const gb = parseInt((e.target as HTMLInputElement).value);
                                        const updated = app.AppConfig.createFrom({ ...config, maxCloudCacheMB: gb * 1024 });
                                        SaveAppConfig(updated).catch(console.error);
                                    }}
                                    style={{ flex: 1 }}
                                />
                                <span style={{ minWidth: 40, textAlign: 'right', fontSize: 'var(--font-13)' }}>
                                    {Math.round((config.maxCloudCacheMB || 10240) / 1024)} GB
                                </span>
                            </span>
                        </div>
                    )}

                    {/* Cached albums list */}
                    {cachedAlbums.length > 0 ? (
                        <div style={{
                            maxHeight: 200,
                            overflowY: 'auto',
                            border: '1px solid var(--color-line)',
                            borderRadius: 6,
                            marginBottom: 10,
                        }}>
                            {cachedAlbums.map((album: any) => (
                                <div key={`${album.providerID}-${album.albumID}`} style={{
                                    display: 'flex',
                                    alignItems: 'center',
                                    justifyContent: 'space-between',
                                    padding: '8px 12px',
                                    borderBottom: '1px solid var(--color-line)',
                                    fontSize: 'var(--font-13)',
                                }}>
                                    <div style={{ flex: 1, minWidth: 0 }}>
                                        <div style={{ fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                                            {album.albumTitle}
                                        </div>
                                        <div style={{ color: 'var(--text-secondary)', fontSize: 'var(--font-12)' }}>
                                            {album.providerID === 'icloud' ? 'iCloud Photos' : album.providerID === 'google_drive' ? 'Google Drive' : album.providerID}
                                            {' \u00B7 '}
                                            {formatBytes(album.sizeBytes || 0)}, {album.fileCount || 0} files
                                            {' \u00B7 Synced '}
                                            {album.syncedAt ? relativeTime(album.syncedAt) : 'unknown'}
                                        </div>
                                    </div>
                                    <button
                                        className="btn icon-btn"
                                        style={{ marginLeft: 8, padding: 4 }}
                                        onClick={() => handleDeleteAlbum(album.providerID, album.albumID, album.albumTitle)}
                                        disabled={deletingAlbum === album.albumID}
                                        title="Remove cached files"
                                    >
                                        <Trash2 size={14} />
                                    </button>
                                </div>
                            ))}
                        </div>
                    ) : (
                        <div style={{ fontSize: 'var(--font-13)', color: 'var(--text-secondary)', padding: '12px 0', textAlign: 'center' }}>
                            No cached albums
                        </div>
                    )}

                    <button
                        className="btn outline"
                        style={{ fontSize: 'var(--font-13)' }}
                        onClick={handleClearAllMirrors}
                        disabled={clearingMirrors || (cachedAlbums.length === 0 && (!mirrorStats || mirrorStats.albumCount === 0))}
                    >
                        <Trash2 size={12} />
                        {clearingMirrors ? 'Clearing...' : 'Clear All Cache'}
                    </button>
                </section>

                <section className="settings-section">
                    <h3 style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                        <Smartphone size={14} />
                        Imported Photos
                    </h3>
                    {imports && (
                        <div style={{ fontSize: 'var(--font-12)', marginBottom: 8 }}>
                            <div style={{ color: 'var(--text-primary)', wordBreak: 'break-all' }}>{imports.dir}</div>
                            {imports.syncProvider && (
                                <div style={{ color: 'var(--color-star)', marginTop: 4 }}>This folder syncs to {imports.syncProvider}</div>
                            )}
                            <div style={{ color: 'var(--text-secondary)', marginTop: 4 }}>
                                New imports go here. Photos you already imported stay where they are.
                            </div>
                        </div>
                    )}
                    {imports?.problem && (
                        <div role="alert" style={{ color: 'var(--color-reject)', fontSize: 'var(--font-12)', marginBottom: 8 }}>{imports.problem}</div>
                    )}
                    {importsError && (
                        <div role="alert" style={{ color: 'var(--color-reject)', fontSize: 'var(--font-12)', marginBottom: 8 }}>{importsError}</div>
                    )}
                    <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 8 }}>
                        {imports?.exists && (
                            <button className="btn outline" style={{ fontSize: 'var(--font-13)' }} title="Open the imports folder"
                                onClick={() => OpenFolderInFinder(imports.dir)}>
                                <FolderOpen size={12} />
                                Show in folder
                            </button>
                        )}
                        <button className="btn outline" style={{ fontSize: 'var(--font-13)' }} disabled={changingImports}
                            onClick={() => changeImportsFolder(ChooseImportsFolder)}>
                            Change…
                        </button>
                        {imports && !imports.isDefault && (
                            <button className="btn outline" style={{ fontSize: 'var(--font-13)' }} disabled={changingImports}
                                onClick={() => changeImportsFolder(UseDefaultImportsFolder)}>
                                Use default
                            </button>
                        )}
                    </div>
                    <div className="settings-info-grid">
                        <span>Total Disk Usage</span>
                        <span>{imports ? formatBytes(imports.totalBytes || 0) : 'Loading...'}</span>
                    </div>
                    {imports && imports.deviceStats && Object.keys(imports.deviceStats).length > 0 && (
                        <div style={{ display: 'flex', flexDirection: 'column', gap: 6, marginTop: 8 }}>
                            {Object.entries(imports.deviceStats as Record<string, number>).map(([serial, bytes]) => (
                                <div key={serial} style={{
                                    display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                                    padding: '6px 10px', borderRadius: 6,
                                    background: 'var(--color-surface)',
                                }}>
                                    <div>
                                        <div style={{ fontSize: 'var(--font-13)', color: 'var(--text-primary)' }}>
                                            {serial.length > 12 ? `${serial.substring(0, 12)}...` : serial}
                                        </div>
                                        <div style={{ fontSize: 'var(--font-11)', color: 'var(--text-secondary)' }}>
                                            {formatBytes(bytes)}
                                        </div>
                                    </div>
                                    <button
                                        className="btn"
                                        style={{ fontSize: 'var(--font-12)', padding: '3px 8px' }}
                                        onClick={() => OpenFolderInFinder(imports.devicePaths[serial])}
                                    >
                                        <FolderOpen size={10} />
                                        Show in folder
                                    </button>
                                </div>
                            ))}
                        </div>
                    )}
                    {(imports?.earlierDirs ?? []).map(dir => (
                        <div key={dir} style={{ fontSize: 'var(--font-12)', color: 'var(--color-star)', marginTop: 8 }}>
                            <div>
                                Photos you imported with earlier versions are still in the cache folder. Tools that clean up caches can delete them, so keep a copy elsewhere.
                            </div>
                            <div style={{ color: 'var(--text-primary)', wordBreak: 'break-all', margin: '4px 0' }}>{dir}</div>
                            <button className="btn outline" style={{ fontSize: 'var(--font-13)' }} onClick={() => OpenFolderInFinder(dir)}>
                                <FolderOpen size={12} />
                                Show earlier imports
                            </button>
                        </div>
                    ))}
                    {imports && (imports.totalBytes || 0) === 0 && !imports.earlierDirs?.length && (
                        <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-muted)', marginTop: 6 }}>
                            No imported photos yet
                        </div>
                    )}
                </section>

                {/* AI Scoring Section */}
                <section className="settings-section">
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <h3>AI Scoring</h3>
                        {/* Master toggle */}
                        <label style={{ position: 'relative', display: 'inline-block', width: 40, height: 22, flexShrink: 0 }}>
                            <input
                                type="checkbox"
                                checked={config.aiScoringEnabled || false}
                                onChange={e => setConfig(app.AppConfig.createFrom({ ...config, aiScoringEnabled: e.target.checked }))}
                                style={{ opacity: 0, width: 0, height: 0 }}
                            />
                            <span style={{
                                position: 'absolute', cursor: 'pointer', top: 0, left: 0, right: 0, bottom: 0,
                                backgroundColor: config.aiScoringEnabled ? 'var(--color-primary)' : 'var(--color-control-line)', borderRadius: 11, transition: 'background-color 0.2s',
                            }} />
                            <span style={{
                                position: 'absolute', height: 18, width: 18,
                                left: config.aiScoringEnabled ? 20 : 2, top: 2,
                                backgroundColor: config.aiScoringEnabled ? 'var(--color-on-primary)' : 'var(--color-raised)',
                                borderRadius: '50%', transition: 'left 0.2s, background-color 0.2s',
                            }} />
                        </label>
                    </div>

                    {config.aiScoringEnabled && (
                        <div style={{ marginTop: 12 }}>
                            {/* Local ONNX provider */}
                            <div style={{
                                background: 'var(--color-base)', borderRadius: 8, padding: 12,
                                border: '1px solid var(--color-line)', marginBottom: 12,
                            }}>
                                <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 6 }}>
                                    <span style={{ width: 6, height: 6, background: 'var(--color-text-2)', borderRadius: '50%', display: 'inline-block' }} />
                                    <span style={{ fontWeight: 600, color: 'var(--text-primary)', fontSize: 'var(--font-13)' }}>Local (ONNX) — Fast, private, on-device</span>
                                </div>
                                <button
                                    className="btn"
                                    style={{ fontSize: 'var(--font-11)', padding: '4px 8px' }}
                                    disabled={downloadingModels}
                                    onClick={() => {
                                        setDownloadingModels(true);
                                        setDownloadResult(null);
                                        import('../../wailsjs/go/app/App').then(({ DownloadAIModels }) => {
                                            DownloadAIModels()
                                                .then(() => {
                                                    setDownloadResult('Ready');
                                                    setDownloadingModels(false);
                                                })
                                                .catch(err => {
                                                    console.warn('[settings] model download failed:', err);
                                                    setDownloadResult(`Failed: ${err}`);
                                                    setDownloadingModels(false);
                                                });
                                        });
                                    }}
                                >
                                    {downloadingModels ? 'Downloading...' : downloadResult === 'Ready' ? 'Downloaded' : 'Download Models (~270 MB)'}
                                </button>
                                {downloadResult && downloadResult !== 'Ready' && (
                                    <div style={{ color: 'var(--color-reject)', fontSize: 'var(--font-11)', marginTop: 4 }}>{downloadResult}</div>
                                )}
                                {downloadResult === 'Ready' && (
                                    <div style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-11)', marginTop: 4 }}>ONNX models ready</div>
                                )}
                            </div>

                            {/* Score weight sliders */}
                            <div style={{ background: 'var(--color-base)', borderRadius: 8, padding: 12, border: '1px solid var(--color-line)' }}>
                                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10 }}>
                                    <span style={{ fontWeight: 600, color: 'var(--text-primary)', fontSize: 'var(--font-13)' }}>Score Weights</span>
                                    <button
                                        onClick={() => setWeights({ aesthetic: 0.30, sharpness: 0.20, face: 0.20, composition: 0.30 })}
                                        style={{ background: 'none', border: 'none', color: 'var(--color-primary)', fontSize: 'var(--font-11)', cursor: 'pointer' }}
                                    >
                                        Reset to Defaults
                                    </button>
                                </div>
                                {(() => {
                                    const total = weights.aesthetic + weights.sharpness + weights.face + weights.composition;
                                    const pct = (v: number) => total > 0 ? Math.round(v / total * 100) : 0;
                                    const sliders: { key: keyof typeof weights; label: string; color: string }[] = [
                                        { key: 'aesthetic', label: 'Aesthetic (AI)', color: 'var(--color-ai)' },
                                        { key: 'sharpness', label: 'Sharpness', color: 'var(--color-text-2)' },
                                        { key: 'face', label: 'Face Quality', color: 'var(--color-star)' },
                                        { key: 'composition', label: 'Composition (AI)', color: 'var(--color-primary)' },
                                    ];
                                    return sliders.map(({ key, label, color }) => (
                                        <div key={key} style={{ marginBottom: 8 }}>
                                            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 2 }}>
                                                <span style={{ fontSize: 'var(--font-12)', color: 'var(--color-text-2)' }}>{label}</span>
                                                <span style={{ fontSize: 'var(--font-12)', color, fontWeight: 600 }}>{pct(weights[key])}%</span>
                                            </div>
                                            <input
                                                type="range" min={0} max={100} step={5}
                                                value={Math.round(weights[key] * 100)}
                                                onChange={e => setWeights(prev => ({ ...prev, [key]: parseInt(e.target.value) / 100 }))}
                                                style={{ width: '100%', accentColor: color }}
                                            />
                                        </div>
                                    ));
                                })()}
                                <div style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)', marginTop: 4 }}>
                                    Weights are auto-normalized to 100%. The score only counts what was measured: faces if there are any, and (AI) parts if the photo was described.
                                </div>
                            </div>

                            {/* VLM Engine card */}
                            <div style={{
                                background: 'var(--color-base)', borderRadius: 8, padding: 12,
                                border: '1px solid var(--color-line)', marginTop: 12,
                            }}>
                                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6 }}>
                                    <span style={{ fontWeight: 600, color: 'var(--text-primary)', fontSize: 'var(--font-13)' }}>VLM Engine</span>
                                    {vlmStatus && (
                                        <span style={{
                                            fontSize: 'var(--font-11)', fontWeight: 600, padding: '2px 8px', borderRadius: 10,
                                            background: vlmStatus.state === 'error' ? 'var(--color-surface)' : 'var(--color-hover)',
                                            color: vlmStatus.state === 'ready' ? 'var(--color-text-2)' : vlmStatus.state === 'error' ? 'var(--color-reject)' : 'var(--color-text-3)',
                                            border: `1px solid ${vlmStatus.state === 'error' ? 'var(--color-reject)' : 'var(--color-line)'}`,
                                        }}>
                                            {vlmStatus.state ?? 'unknown'}
                                        </span>
                                    )}
                                </div>

                                {vlmStatus?.setupIssue && (
                                    <div role="alert" style={{ fontSize: 'var(--font-12)', color: 'var(--color-star)', marginBottom: 8 }}>
                                        {vlmStatus.setupIssue}
                                    </div>
                                )}

                                {vlmStatus && vlmStatus.modelName && (
                                    <div style={{ marginBottom: 8 }}>
                                        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                                            <span style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)' }}>
                                                {vlmStatus.modelName} — {vlmStatus.backend} — {vlmStatus.hardwareTier} tier
                                            </span>
                                            {setShowAIOnboarding && (
                                                <button
                                                    style={{ background: 'none', border: 'none', color: 'var(--color-primary)', fontSize: 'var(--font-11)', cursor: 'pointer', padding: 0, textDecoration: 'underline' }}
                                                    onClick={() => setShowAIOnboarding(true)}
                                                >
                                                    Change Model
                                                </button>
                                            )}
                                        </div>
                                        {/* Stats row */}
                                        <div style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)', marginTop: 4 }}>
                                            Inferences: {vlmStatus.inferCount ?? 0} | RAM: {vlmStatus.ramUsageMB ?? 0} MB | Restarts: {vlmStatus.restartCount ?? 0}
                                            {vlmStatus.state === 'ready' && vlmStatus.uptime ? ` | Up: ${vlmStatus.uptime}` : ''}
                                        </div>
                                    </div>
                                )}

                                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                                    <button
                                        className="settings-btn"
                                        disabled={vlmLoading || !vlmStatus?.modelName || vlmStatus?.state === 'ready'}
                                        onClick={() => {
                                            setVlmLoading(true);
                                            setVlmError(null);
                                            import('../../wailsjs/go/app/App').then((mod: any) => {
                                                if (typeof mod.StartVLMEngine !== 'function') {
                                                    setVlmLoading(false);
                                                    return;
                                                }
                                                mod.StartVLMEngine()
                                                    .then(() => import('../../wailsjs/go/app/App'))
                                                    .then((m: any) => typeof m.GetVLMDetailedStatus === 'function' ? m.GetVLMDetailedStatus() : (typeof m.GetVLMStatus === 'function' ? m.GetVLMStatus() : null))
                                                    .then((s: any) => {
                                                        console.debug('[settings] VLM started, status:', s);
                                                        if (s) setVlmStatus(s);
                                                    })
                                                    .catch((e: any) => {
                                                        console.error('[settings] failed to start VLM:', e);
                                                        setVlmError('The engine could not start: ' + String(e?.message ?? e));
                                                    })
                                                    .finally(() => setVlmLoading(false));
                                            });
                                        }}
                                    >
                                        {modelCheck !== null ? `Checking the model: ${modelCheck}%` : vlmLoading ? 'Starting...' : 'Start'}
                                    </button>
                                    <button
                                        className="settings-btn"
                                        disabled={vlmLoading || vlmStatus?.state !== 'ready'}
                                        onClick={() => {
                                            setVlmLoading(true);
                                            setVlmError(null);
                                            import('../../wailsjs/go/app/App').then((mod: any) => {
                                                if (typeof mod.StopVLMEngine !== 'function') {
                                                    setVlmLoading(false);
                                                    return;
                                                }
                                                mod.StopVLMEngine()
                                                    .then(() => import('../../wailsjs/go/app/App'))
                                                    .then((m: any) => typeof m.GetVLMDetailedStatus === 'function' ? m.GetVLMDetailedStatus() : (typeof m.GetVLMStatus === 'function' ? m.GetVLMStatus() : null))
                                                    .then((s: any) => {
                                                        console.debug('[settings] VLM stopped, status:', s);
                                                        if (s) setVlmStatus(s);
                                                    })
                                                    .catch((e: any) => console.error('[settings] failed to stop VLM:', e))
                                                    .finally(() => setVlmLoading(false));
                                            });
                                        }}
                                    >
                                        Stop
                                    </button>
                                </div>

                                {vlmStatus && (vlmStatus.modelName || vlmStatus.setupIssue) && (
                                    <div style={{ marginTop: 8 }}>
                                        {confirmDeleteModel ? (
                                            <div style={{
                                                background: 'var(--color-surface)', border: '1px solid var(--color-reject)',
                                                borderRadius: 6, padding: '8px 10px', fontSize: 'var(--font-12)',
                                            }}>
                                                <div style={{ color: 'var(--text-primary)', marginBottom: 8 }}>
                                                    Delete the model and runtime files? This cannot be undone.
                                                </div>
                                                <div style={{ display: 'flex', gap: 6 }}>
                                                    <button className="btn outline" style={{ fontSize: 'var(--font-12)', padding: '3px 10px' }}
                                                        onClick={() => setConfirmDeleteModel(false)}>
                                                        Cancel
                                                    </button>
                                                    <button
                                                        className="btn"
                                                        style={{ fontSize: 'var(--font-12)', padding: '3px 10px', backgroundColor: 'var(--color-danger)', borderColor: 'var(--color-danger)', color: 'var(--color-on-danger)' }}
                                                        disabled={deletingModel}
                                                        onClick={() => {
                                                            setDeletingModel(true);
                                                            setVlmError(null);
                                                            import('../../wailsjs/go/app/App').then((mod: any) => {
                                                                if (typeof mod.DeleteVLMModel !== 'function') {
                                                                    setDeletingModel(false);
                                                                    setConfirmDeleteModel(false);
                                                                    return;
                                                                }
                                                                mod.DeleteVLMModel()
                                                                    .then(() => import('../../wailsjs/go/app/App'))
                                                                    .then((m: any) => typeof m.GetVLMDetailedStatus === 'function' ? m.GetVLMDetailedStatus() : (typeof m.GetVLMStatus === 'function' ? m.GetVLMStatus() : null))
                                                                    .then((s: any) => {
                                                                        console.debug('[settings] VLM status after delete:', s);
                                                                        setVlmStatus(s);
                                                                        setAiStorage(null);
                                                                        import('../../wailsjs/go/app/App').then((m: any) => {
                                                                            if (typeof m.GetAIStorageInfo === 'function') {
                                                                                m.GetAIStorageInfo().then((info: any) => setAiStorage(info)).catch(() => {});
                                                                            }
                                                                        });
                                                                    })
                                                                    .catch((e: any) => {
                                                                        console.error('[settings] failed to delete VLM model:', e);
                                                                        setVlmError('The model could not be deleted: ' + String(e?.message ?? e));
                                                                    })
                                                                    .finally(() => {
                                                                        setDeletingModel(false);
                                                                        setConfirmDeleteModel(false);
                                                                    });
                                                            });
                                                        }}
                                                    >
                                                        {deletingModel ? 'Deleting...' : 'Delete'}
                                                    </button>
                                                </div>
                                            </div>
                                        ) : (
                                            <button
                                                className="settings-btn"
                                                style={{ fontSize: 'var(--font-11)', color: 'var(--color-reject)', borderColor: 'var(--color-reject)', background: 'var(--color-surface)' }}
                                                onClick={() => setConfirmDeleteModel(true)}
                                            >
                                                Delete Model
                                            </button>
                                        )}
                                    </div>
                                )}

                                {vlmError && (
                                    <div role="alert" style={{ fontSize: 'var(--font-12)', color: 'var(--color-reject)', marginTop: 8, maxHeight: 120, overflowY: 'auto', overflowWrap: 'anywhere' }}>
                                        {vlmError}
                                    </div>
                                )}

                                <label style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 10, cursor: 'pointer', fontSize: 'var(--font-12)', color: 'var(--text-secondary)' }}>
                                    <input
                                        type="checkbox"
                                        checked={config.keepAIEngineRunning || false}
                                        onChange={e => setConfig(app.AppConfig.createFrom({ ...config, keepAIEngineRunning: e.target.checked }))}
                                        style={{ accentColor: 'var(--color-primary)' }}
                                    />
                                    Keep AI Engine Running
                                </label>

                                {(!vlmStatus || !vlmStatus.modelName) && setShowAIOnboarding && (
                                    <button
                                        className="settings-btn"
                                        style={{ marginTop: 10, width: '100%' }}
                                        onClick={() => setShowAIOnboarding(true)}
                                    >
                                        Set Up AI Model
                                    </button>
                                )}
                            </div>

                            {/* Custom Instructions */}
                            <div style={{ marginTop: 12 }}>
                                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', marginBottom: 4 }}>
                                    <span style={{ fontWeight: 600, color: 'var(--text-primary)', fontSize: 'var(--font-13)' }}>Custom Instructions</span>
                                    <span style={{ fontSize: 'var(--font-11)', color: 'var(--color-text-3)' }}>{customInstructions.length}/500</span>
                                </div>
                                <div style={{ fontSize: 'var(--font-11)', color: 'var(--text-secondary)', marginBottom: 6 }}>
                                    Appended to every scoring request. Changes apply to new analyses only.
                                </div>
                                <textarea
                                    value={customInstructions}
                                    maxLength={500}
                                    onChange={e => setCustomInstructions(e.target.value)}
                                    onBlur={() => {
                                        // Send straight to the VLM setter so the manager picks up the change
                                        // for the next analysis without waiting for SaveAppConfig. The setter
                                        // returns the sanitized string so we can reflect any rejected lines.
                                        import('../../wailsjs/go/app/App').then((mod: any) => {
                                            if (typeof mod.SetVLMCustomInstructions !== 'function') return;
                                            mod.SetVLMCustomInstructions(customInstructions)
                                                .then((sanitized: string) => {
                                                    if (sanitized !== customInstructions) {
                                                        setCustomInstructions(sanitized);
                                                    }
                                                })
                                                .catch((e: any) => console.error('[settings] failed to save custom instructions:', e));
                                        }).catch(() => {});
                                    }}
                                    placeholder="e.g. Prefer photos with natural lighting. Penalise motion blur."
                                    style={{
                                        width: '100%',
                                        minHeight: 72,
                                        resize: 'vertical',
                                        background: 'var(--color-canvas)',
                                        border: '1px solid var(--color-line)',
                                        borderRadius: 6,
                                        color: 'var(--text-primary)',
                                        fontFamily: 'ui-monospace, SFMono-Regular, monospace',
                                        fontSize: 'var(--font-12)',
                                        padding: '8px 10px',
                                        lineHeight: 1.5,
                                        boxSizing: 'border-box',
                                    }}
                                />
                            </div>

                            {/* AI Storage */}
                            <div style={{
                                background: 'var(--color-base)', borderRadius: 8, padding: 12,
                                border: '1px solid var(--color-line)', marginTop: 12,
                            }}>
                                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
                                    <span style={{ fontWeight: 600, color: 'var(--text-primary)', fontSize: 'var(--font-13)' }}>
                                        AI Storage{aiStorage ? `: ${aiStorage.totalMB ?? 0} MB` : ''}
                                    </span>
                                </div>

                                {aiStorage ? (
                                    <div style={{ marginBottom: 10 }}>
                                        {/* Storage breakdown bar */}
                                        {(() => {
                                            const total = Math.max(aiStorage.totalMB || 1, 1);
                                            const segments = [
                                                { label: `Model (${aiStorage.modelSizeMB ?? 0} MB)`, value: aiStorage.modelSizeMB ?? 0, color: 'var(--color-ai)' },
                                                { label: `Runtime (${aiStorage.runtimeSizeMB ?? 0} MB)`, value: aiStorage.runtimeSizeMB ?? 0, color: 'var(--color-text-2)' },
                                                { label: `Scores DB (${aiStorage.scoresDBSizeMB ?? 0} MB)`, value: aiStorage.scoresDBSizeMB ?? 0, color: 'var(--color-star)' },
                                            ];
                                            return (
                                                <>
                                                    <div style={{ display: 'flex', height: 8, borderRadius: 4, overflow: 'hidden', marginBottom: 8, background: 'var(--color-canvas)' }}>
                                                        {segments.map(s => (
                                                            <div key={s.label} style={{
                                                                width: `${Math.min(100, (s.value / total) * 100)}%`,
                                                                background: s.color,
                                                                transition: 'width 0.3s ease',
                                                            }} />
                                                        ))}
                                                    </div>
                                                    <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
                                                        {segments.map(s => (
                                                            <div key={s.label} style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                                                                <span style={{ width: 8, height: 8, borderRadius: '50%', background: s.color, display: 'inline-block', flexShrink: 0 }} />
                                                                <span style={{ fontSize: 'var(--font-11)', color: 'var(--text-secondary)' }}>{s.label}</span>
                                                            </div>
                                                        ))}
                                                    </div>
                                                </>
                                            );
                                        })()}
                                    </div>
                                ) : (
                                    <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', marginBottom: 10 }}>
                                        No AI data on disk
                                    </div>
                                )}

                                {confirmClearAIData ? (
                                    <div style={{
                                        background: 'var(--color-surface)', border: '1px solid var(--color-reject)',
                                        borderRadius: 6, padding: '8px 10px', fontSize: 'var(--font-12)',
                                    }}>
                                        <div style={{ color: 'var(--text-primary)', marginBottom: 8 }}>
                                            Clear all VLM scores and rankings? This cannot be undone.
                                        </div>
                                        <div style={{ display: 'flex', gap: 6 }}>
                                            <button className="btn outline" style={{ fontSize: 'var(--font-12)', padding: '3px 10px' }}
                                                onClick={() => setConfirmClearAIData(false)}>
                                                Cancel
                                            </button>
                                            <button
                                                className="btn"
                                                style={{ fontSize: 'var(--font-12)', padding: '3px 10px', backgroundColor: 'var(--color-danger)', borderColor: 'var(--color-danger)', color: 'var(--color-on-danger)' }}
                                                disabled={clearingAIData}
                                                onClick={() => {
                                                    setClearingAIData(true);
                                                    import('../../wailsjs/go/app/App').then((mod: any) => {
                                                        if (typeof mod.ClearAllVLMData !== 'function') {
                                                            setClearingAIData(false);
                                                            setConfirmClearAIData(false);
                                                            return;
                                                        }
                                                        mod.ClearAllVLMData()
                                                            .then(() => import('../../wailsjs/go/app/App'))
                                                            .then((m: any) => typeof m.GetAIStorageInfo === 'function' ? m.GetAIStorageInfo() : null)
                                                            .then((info: any) => {
                                                                console.debug('[settings] AI storage after clear:', info);
                                                                if (info) setAiStorage(info);
                                                            })
                                                            .catch((e: any) => console.error('[settings] failed to clear AI data:', e))
                                                            .finally(() => {
                                                                setClearingAIData(false);
                                                                setConfirmClearAIData(false);
                                                            });
                                                    });
                                                }}
                                            >
                                                {clearingAIData ? 'Clearing...' : 'Clear'}
                                            </button>
                                        </div>
                                    </div>
                                ) : (
                                    <button
                                        className="btn outline"
                                        style={{ fontSize: 'var(--font-12)', color: 'var(--color-reject)', borderColor: 'var(--color-reject)' }}
                                        onClick={() => setConfirmClearAIData(true)}
                                    >
                                        <Trash2 size={12} />
                                        Clear AI Data
                                    </button>
                                )}
                            </div>
                        </div>
                    )}
                </section>

                <section className="settings-section">
                    <h3>System Info</h3>
                    <div className="settings-info-grid">
                        <span>OS</span><span>{config.probe.OS} / {config.probe.Arch}</span>
                        <span>CPU Cores</span><span>{config.probe.CPUs}</span>
                        <span>RAM</span><span>{config.probe.RAMMB} MB</span>
                        <span>FFmpeg</span><span>{config.probe.FFmpegReady
                            ? <><Check size={14} strokeWidth={1.5} aria-hidden="true" style={{ color: 'var(--color-text-2)', verticalAlign: 'middle' }} /> Available</>
                            : <><X size={14} strokeWidth={1.5} aria-hidden="true" style={{ color: 'var(--color-reject)', verticalAlign: 'middle' }} /> Not found</>}</span>
                        <span>Storage</span><span>{config.probe.StorageHint}</span>
                    </div>
                </section>

                <section className="settings-section">
                    <h3>Performance Tuning</h3>
                    <label className="settings-label">
                        Max Connections
                        <span className="settings-hint">(media server concurrent requests, 10–50)</span>
                        <input type="range" min={10} max={50} value={config.maxConnections}
                            onChange={e => setConfig(app.AppConfig.createFrom({ ...config, maxConnections: +e.target.value }))} />
                        <span>{config.maxConnections}</span>
                    </label>
                    <label className="settings-label">
                        Thumbnail Workers
                        <span className="settings-hint">(parallel thumbnail generation, 2–8)</span>
                        <input type="range" min={2} max={8} value={config.thumbnailWorkers}
                            onChange={e => setConfig(app.AppConfig.createFrom({ ...config, thumbnailWorkers: +e.target.value }))} />
                        <span>{config.thumbnailWorkers}</span>
                    </label>
                    <label className="settings-label">
                        Scanner Workers
                        <span className="settings-hint">(parallel video duration probing, 1–4)</span>
                        <input type="range" min={1} max={4} value={config.scannerWorkers}
                            onChange={e => setConfig(app.AppConfig.createFrom({ ...config, scannerWorkers: +e.target.value }))} />
                        <span>{config.scannerWorkers}</span>
                    </label>
                </section>

                <section className="settings-section">
                    <h3>Diagnostics</h3>
                    <Diagnostics />
                </section>

                {saveError && (
                    <div style={{ color: 'var(--color-reject)', fontSize: 'var(--font-12)', padding: '0 1.5rem', marginBottom: '0.5rem' }}>
                        {saveError}
                    </div>
                )}

                <div className="settings-footer">
                    <button className="btn outline" onClick={handleReset}>
                        <RotateCcw size={14} /> Reset to Defaults
                    </button>
                    <button className="btn btn-primary" onClick={handleSave} disabled={saving}>
                        {saving ? 'Saving...' : 'Save'}
                    </button>
                </div>
            </div>
        </div>
    );
}
