import { useState, useEffect, useEffectEvent, useRef, useCallback, useMemo } from 'react';
import { Sidebar } from './components/Sidebar';
import { Grid } from './components/Grid';
import { Viewer } from './components/Viewer';
import { SettingsModal } from './components/SettingsModal';
import { AboutModal } from './components/AboutModal';
import { HelpModal } from './components/HelpModal';
import { CloudSourceModal } from './components/CloudSourceModal';
import { DeviceImportModal } from './components/DeviceImportModal';
import { ReanalyzeModal } from './components/ReanalyzeModal';
import { ImportsMoveModal } from './components/ImportsMoveModal';
import { DuplicateReviewModal } from './components/DuplicateReviewModal';
import { UpdateToast } from './components/UpdateToast';
import { WhatsNewModal } from './components/WhatsNewModal';
import { AIProgressModal } from './components/AIProgressModal';
import { AIOnboardingModal } from './components/AIOnboardingModal';
import { SelectDirectory, ScanDirectory, FindDuplicates, MoveDuplicates, UndoDuplicateMove, CancelDeduplicate, GetExportedStatus, GetSelections, ToggleSelection, SetPhotoRating, GetRatingsForDirectory, CheckDedupStatus, PreloadThumbnailsForPhotos, GetAppConfig, ShouldShowWhatsNew, GetAIScoringStatus, GetPhotoAIScore, GetAIResults, RunAIAnalysis, ClearAIData, OpenFolderInFinder } from '../wailsjs/go/app/App';
import { model as appModel, app as appTypes, storage } from '../wailsjs/go/models';
import { EventsOn, EventsOff } from '../wailsjs/runtime/runtime';
import AIPanel from './components/AIPanel';
import { BottomBar } from './components/BottomBar';
import { mediaURL } from './mediaURL';
import { isShortcutBlocked } from './shortcuts';

interface SystemMetrics {
    cpu: number;
    ram: number;
    diskRead: number;
    diskWrite: number;
    netSent: number;
    netRecv: number;
}

function App() {
    const [photos, setPhotos] = useState<appModel.Photo[]>([]);
    const [duplicateGroups, setDuplicateGroups] = useState<appModel.Photo[][]>([]);
    const [selectedPaths, setSelectedPaths] = useState<Set<string>>(new Set());
    const [exportedPaths, setExportedPaths] = useState<Set<string>>(new Set());
    const [currentDir, setCurrentDir] = useState<string>('');
    const [activePhoto, setActivePhoto] = useState<appModel.Photo | null>(null);
    const [activePhotoPath, setActivePhotoPath] = useState<string>('');
    const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const [loading, setLoading] = useState(false);
    const [isDeduplicating, setIsDeduplicating] = useState(false);
    const [dedupeProgress, setDedupeProgress] = useState<{current: number, total: number, message: string} | null>(null);
    const [elapsedTime, setElapsedTime] = useState('');
    const [theme, setTheme] = useState<string>('dark');
    const [sysMetrics, setSysMetrics] = useState<SystemMetrics | null>(null);
    const [exportSuccess, setExportSuccess] = useState<string | null>(null);
    const [ratings, setRatings] = useState<Record<string, number>>({});
    const [aiScores, setAiScores] = useState<Record<string, { score: number; faceCount: number }>>({});
    const [aiPanelVisible, setAiPanelVisible] = useState(false);
    const [isAnalyzing, setIsAnalyzing] = useState(false);
    const [aiProgress, setAiProgress] = useState<{ scored: number; total: number; phase: string } | null>(null);
    const [aiClusters, setAiClusters] = useState<storage.FaceCluster[]>([]);
    const [confirmReanalyze, setConfirmReanalyze] = useState(false);
    const [aiHiddenPeople, setAiHiddenPeople] = useState<storage.FaceCluster[]>([]);
    const [finishedAnalyses, setFinishedAnalyses] = useState(0);
    // Photos whose score arrived since the saved results were last requested.
    const liveScores = useRef(new Set<string>());
    const [aiEnabled, setAiEnabled] = useState(false);
    const [aiProviderName, setAiProviderName] = useState('');
    const [aiProviderReady, setAiProviderReady] = useState(false);
    const [aiSortByScore, setAiSortByScore] = useState(false);
    const [aiMinQuality, setAiMinQuality] = useState(0);
    const [aiHasFaces, setAiHasFaces] = useState(false);
    const [aiFaceFilter, setAiFaceFilter] = useState<number[]>([]);
    const [showAIModal, setShowAIModal] = useState(false);
    const [aiStartError, setAiStartError] = useState<string | null>(null);
    // Remounts the modal per run, so a finished run never hides the next one.
    const [aiRunId, setAiRunId] = useState(0);
    const [activePhotoDetections, setActivePhotoDetections] = useState<storage.FaceDetection[]>([]);
    const [vlmStatus, setVlmStatus] = useState<{ state: string; modelName: string; backend: string } | null>(null);
    const [showAIOnboarding, setShowAIOnboarding] = useState(false);
    const [dedupCompleted, setDedupCompleted] = useState(false);
    const [duplicatePlan, setDuplicatePlan] = useState<appTypes.DuplicateGroup[] | null>(null);
    const [duplicateUndoCount, setDuplicateUndoCount] = useState(0);
    const [notComparedNote, setNotComparedNote] = useState('');
    const [dedupeNotice, setDedupeNotice] = useState<string | null>(null);
    const [scanNotice, setScanNotice] = useState<string | null>(null);
    const [videoToolsMissing, setVideoToolsMissing] = useState(false);
    const [thumbProgress, setThumbProgress] = useState<{current: number, total: number, heicCount?: number, heicDecoder?: string} | null>(null);
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [aboutOpen, setAboutOpen] = useState(false);
    const [helpOpen, setHelpOpen] = useState(false);
    const [cloudOpen, setCloudOpen] = useState(false);
    const [deviceImportOpen, setDeviceImportOpen] = useState(false);
    const [whatsNewOpen, setWhatsNewOpen] = useState(false);
    const [probe, setProbe] = useState<{ OS: string } | undefined>(undefined);
    const [deviceToast, setDeviceToast] = useState<{ name: string; serial: string } | null>(null);
    const [gridColumns, setGridColumns] = useState(1);

    // Streaming scan: accumulate batches in ref, flush to state via rAF
    const scanPhotosRef = useRef<appModel.Photo[]>([]);
    const scanRafRef = useRef<number>(0);
    const scanUnsubRef = useRef<(() => void)[]>([]);
    // Counts folder loads. A load that is no longer the newest must not touch the state.
    const loadSeqRef = useRef(0);
    const thumbSeqRef = useRef(0);

    const flushScanPhotos = useCallback(() => {
        setPhotos([...scanPhotosRef.current]);
        scanRafRef.current = 0;
    }, []);

    const appendScanBatch = useCallback((batch: appModel.Photo[]) => {
        if (!batch || batch.length === 0) return;
        // Wails events deliver raw objects — wrap them as Photo instances
        const wrapped = batch.map((p: any) => appModel.Photo.createFrom(p));
        scanPhotosRef.current = [...scanPhotosRef.current, ...wrapped];
        if (!scanRafRef.current) {
            scanRafRef.current = requestAnimationFrame(flushScanPhotos);
        }
    }, [flushScanPhotos]);

    const cleanupScanEvents = useCallback(() => {
        for (const unsub of scanUnsubRef.current) {
            unsub();
        }
        scanUnsubRef.current = [];
        if (scanRafRef.current) {
            cancelAnimationFrame(scanRafRef.current);
            scanRafRef.current = 0;
        }
    }, []);

    useEffect(() => {
        EventsOn('sys-metrics', (data: any) => {
            setSysMetrics(data);
        });
        return () => { EventsOff('sys-metrics'); };
    }, []);

    // Cleanup scan events on unmount
    useEffect(() => {
        return () => {
            cleanupScanEvents();
        };
    }, [cleanupScanEvents]);

    // Refresh AI scoring status from backend
    const refreshAIStatus = () => {
        GetAIScoringStatus().then((status: appTypes.AIScoringStatus) => {
            console.log('[ai] status refreshed:', status);
            setAiEnabled(status?.enabled ?? false);
            if (status?.plugins && status.plugins.length > 0) {
                const ready = status.plugins.find((p: any) => p.available);
                if (ready) {
                    setAiProviderReady(true);
                    setAiProviderName(ready.name || '');
                } else {
                    setAiProviderReady(false);
                    setAiProviderName(status.plugins[0]?.name || '');
                }
            }
        }).catch((err: unknown) => console.warn('[ai] status unavailable:', err));
    };

    // Load probe info (OS detection for conditional UI) + AI status
    useEffect(() => {
        const loadBackendState = () => {
            GetAppConfig().then(cfg => {
                if (cfg?.probe) setProbe(cfg.probe);
            }).catch(console.error);
            refreshAIStatus();
        };
        // The backend may still be starting, so load again once it reports ready.
        const unsubscribe = EventsOn('app-ready', loadBackendState);
        loadBackendState();
        ShouldShowWhatsNew().then(show => {
            if (show) setWhatsNewOpen(true);
        }).catch(console.error);
        return unsubscribe;
    }, []);

    // Device auto-detect toast
    useEffect(() => {
        const connectHandler = (data: any) => {
            console.log('[device] auto-detected:', data);
            setDeviceToast({ name: data?.name || 'Device', serial: data?.serial || '' });
        };
        const disconnectHandler = () => {
            setDeviceToast(null);
        };
        EventsOn('device-connected', connectHandler);
        EventsOn('device-disconnected', disconnectHandler);
        return () => {
            EventsOff('device-connected');
            EventsOff('device-disconnected');
        };
    }, []);

    // AI event listeners — AIProgressModal handles step/progress/complete events internally.
    // App.tsx only needs to update the aiScores map per-photo and reload the results on complete.
    useEffect(() => {
        const scoredHandler = (data: any) => {
            console.log('[ai] photo-scored:', data?.path);
            if (data?.path && data?.score != null) {
                liveScores.current.add(data.path);
                setAiScores(prev => ({
                    ...prev,
                    [data.path]: { score: data.score, faceCount: data.faceCount ?? 0 },
                }));
            }
        };
        const completeHandler = (data: any) => {
            console.log('[ai] complete, clusters:', data?.clusters);
            setIsAnalyzing(false);
            setAiProgress(null);
            // The event only has the number of clusters.
            setFinishedAnalyses(n => n + 1);
        };
        const errorHandler = (data: any) => {
            console.error('[ai] error:', data?.error || data?.message);
            setIsAnalyzing(false);
            setAiProgress(null);
        };
        const vlmUnsub = EventsOn("vlm:state-change", (evt: any) => {
            console.log('[vlm] state-change:', evt?.state, evt?.modelName);
            setVlmStatus({ state: evt.state, modelName: evt.modelName || '', backend: evt.backend || '' });
        });
        EventsOn('ai:photo-scored', scoredHandler);
        EventsOn('ai:complete', completeHandler);
        EventsOn('ai:error', errorHandler);
        return () => {
            vlmUnsub();
            EventsOff('ai:photo-scored');
            EventsOff('ai:complete');
            EventsOff('ai:error');
        };
    }, []);

    useEffect(() => {
        setAiScores({});
        setAiClusters([]);
        setAiHiddenPeople([]);
        setAiFaceFilter([]);
    }, [currentDir]);

    // Analysis only sends events for newly scored photos, so earlier results have
    // to be loaded, or badges, sorting and re-analyzing are missing after a restart.
    useEffect(() => {
        if (!currentDir) return;
        let stale = false;
        liveScores.current.clear();
        GetAIResults(currentDir).then(results => {
            if (stale) return;
            const saved = Object.fromEntries((results?.scores ?? []).map(s =>
                [s.photoPath, { score: s.overallScore, faceCount: s.faceCount }]));
            // Saved scores follow the current weights, unlike those shown before.
            // Only scores that arrived while loading are newer.
            const live = new Set(liveScores.current);
            setAiScores(prev => ({
                ...saved,
                ...Object.fromEntries(Object.entries(prev).filter(([path]) => live.has(path) || !(path in saved))),
            }));
            const people = results?.clusters ?? [];
            setAiClusters(people);
            setAiHiddenPeople(results?.hiddenClusters ?? []);
            // Merged, hidden and regrouped people are gone. Filtering by them would
            // leave an empty grid.
            setAiFaceFilter(prev => prev.filter(id => people.some(c => c.id === id)));
        }).catch(err => console.error('[ai] failed to load saved results:', err));
        return () => { stale = true; };
    }, [currentDir, finishedAnalyses]);

    // displayPhotos: apply AI sort/filter on top of the raw photos list
    const displayPhotos = useMemo(() => {
        let result = photos;

        // Filter by min quality threshold
        if (aiMinQuality > 0) {
            result = result.filter(p => {
                const s = aiScores[p.Path];
                if (!s) return false;
                return s.score * 100 >= aiMinQuality;
            });
        }

        // Filter: must have faces
        if (aiHasFaces) {
            result = result.filter(p => {
                const s = aiScores[p.Path];
                return s && s.faceCount > 0;
            });
        }

        // Filter by face cluster
        if (aiFaceFilter.length > 0) {
            const shown = new Set(aiClusters
                .filter(c => aiFaceFilter.includes(c.id))
                .flatMap(c => c.photoPaths ?? []));
            result = result.filter(p => shown.has(p.Path));
        }

        // Sort by AI score (descending)
        if (aiSortByScore) {
            result = [...result].sort((a, b) => {
                const sa = aiScores[a.Path]?.score ?? 0;
                const sb = aiScores[b.Path]?.score ?? 0;
                return sb - sa;
            });
        }

        return result;
    }, [photos, aiScores, aiMinQuality, aiHasFaces, aiFaceFilter, aiSortByScore, aiClusters]);

    const toPanelPerson = (c: storage.FaceCluster) => ({
        id: c.id,
        label: c.label,
        count: c.photoCount,
        thumbnail: mediaURL(photos.find(p => p.Path === c.representativePath)?.ThumbnailPath || c.representativePath),
    });

    // Cleanup debounce timer on unmount
    useEffect(() => {
        return () => {
            if (debounceTimerRef.current) clearTimeout(debounceTimerRef.current);
        };
    }, []);

    // Listen to deduplication progress events
    const phaseStartRef = useRef<{ time: number; message: string } | null>(null);
    const [eta, setEta] = useState<string | null>(null);

    useEffect(() => {
        const handler = (data: any) => {
            setDedupeProgress(data);

            // Track phase changes for ETA calculation
            if (!phaseStartRef.current || phaseStartRef.current.message !== data.message) {
                phaseStartRef.current = { time: Date.now(), message: data.message };
                setEta(null);
            } else if (data.current > 0 && data.total > 0) {
                const elapsed = (Date.now() - phaseStartRef.current.time) / 1000; // seconds
                const itemsPerSec = data.current / elapsed;
                const remaining = data.total - data.current;
                if (itemsPerSec > 0 && remaining > 0) {
                    const secsLeft = remaining / itemsPerSec;
                    if (secsLeft < 60) {
                        setEta(`~${Math.ceil(secsLeft)}s remaining`);
                    } else {
                        const mins = Math.floor(secsLeft / 60);
                        const secs = Math.ceil(secsLeft % 60);
                        setEta(`~${mins}m ${secs}s remaining`);
                    }
                } else {
                    setEta(null);
                }
            }
        };
        // Use global window.runtime injected by Wails
        if ((window as any).runtime) {
            (window as any).runtime.EventsOn("dedupe-progress", handler);
        }
        return () => {
            if ((window as any).runtime) {
                (window as any).runtime.EventsOff("dedupe-progress");
            }
        };
    }, []);

    // Track elapsed time while deduplicating
    useEffect(() => {
        if (!isDeduplicating) {
            setElapsedTime('');
            return;
        }
        const startTime = Date.now();
        const interval = setInterval(() => {
            const secs = Math.floor((Date.now() - startTime) / 1000);
            setElapsedTime(secs < 60 ? `${secs}s elapsed` : `${Math.floor(secs / 60)}m ${secs % 60}s elapsed`);
        }, 1000);
        return () => clearInterval(interval);
    }, [isDeduplicating]);

    const setActivePhotoDebounced = useCallback((photo: appModel.Photo) => {
        if (debounceTimerRef.current) clearTimeout(debounceTimerRef.current);
        debounceTimerRef.current = setTimeout(() => {
            setActivePhoto(photo);
        }, 80);
    }, []);

    // Menu bar event listeners
    useEffect(() => {
        const off1 = EventsOn('menu:settings', () => setSettingsOpen(true));
        const off2 = EventsOn('menu:ai-panel', () => setAiPanelVisible(prev => !prev));
        return () => { off1(); off2(); };
    }, []);

    const handleToggleSelection = useCallback(async (path: string) => {
        const newSelected = new Set(selectedPaths);
        const isSelected = !newSelected.has(path);
        if (isSelected) {
            newSelected.add(path);
        } else {
            newSelected.delete(path);
        }
        setSelectedPaths(newSelected);
        try {
            await ToggleSelection(path, currentDir, isSelected);
        } catch (e) {
            console.error(e);
            // Revert on error
            const revertSelected = new Set(newSelected);
            if (isSelected) {
                revertSelected.delete(path);
            } else {
                revertSelected.add(path);
            }
            setSelectedPaths(revertSelected);
        }
    }, [selectedPaths, currentDir]);

    // Keyboard shortcut listener
    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            // Cmd+, or Ctrl+, → Settings
            if ((e.metaKey || e.ctrlKey) && e.key === ',') {
                e.preventDefault();
                setSettingsOpen(true);
                return;
            }
            // Cmd+I or Ctrl+I → Toggle AI Panel
            if ((e.metaKey || e.ctrlKey) && (e.key === 'i' || e.key === 'I')) {
                e.preventDefault();
                setAiPanelVisible(prev => !prev);
                return;
            }
            if (isShortcutBlocked(e)) {
                console.debug('[shortcuts] ignored: a text box or dialog has the keyboard');
                return;
            }
            if (e.key === 'a' || e.key === 'A') {
                setAiPanelVisible(prev => !prev);
            } else if (e.key === 's' || e.key === 'S') {
                if (activePhotoPath) {
                    handleToggleSelection(activePhotoPath);
                }
            } else if (e.key === 'ArrowRight') {
                e.preventDefault();
                if (displayPhotos.length > 0) {
                    const currentIndex = activePhotoPath ? displayPhotos.findIndex(p => p.Path === activePhotoPath) : -1;
                    if (currentIndex < displayPhotos.length - 1) {
                        const nextPhoto = displayPhotos[currentIndex + 1];
                        setActivePhotoPath(nextPhoto.Path);
                        setActivePhotoDebounced(nextPhoto);
                        document.getElementById(`thumb-${nextPhoto.Path.replace(/[^a-zA-Z0-9]/g, '-')}`)
                            ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
                    }
                }
            } else if (e.key === 'ArrowLeft') {
                e.preventDefault();
                if (displayPhotos.length > 0) {
                    const currentIndex = activePhotoPath ? displayPhotos.findIndex(p => p.Path === activePhotoPath) : -1;
                    if (currentIndex > 0) {
                        const prevPhoto = displayPhotos[currentIndex - 1];
                        setActivePhotoPath(prevPhoto.Path);
                        setActivePhotoDebounced(prevPhoto);
                        document.getElementById(`thumb-${prevPhoto.Path.replace(/[^a-zA-Z0-9]/g, '-')}`)
                            ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
                    }
                }
            } else if (e.key === 'ArrowDown') {
                e.preventDefault();
                if (displayPhotos.length > 0) {
                    const currentIndex = activePhotoPath ? displayPhotos.findIndex(p => p.Path === activePhotoPath) : -1;
                    const targetIndex = Math.min(currentIndex + gridColumns, displayPhotos.length - 1);
                    if (targetIndex !== currentIndex) {
                        const nextPhoto = displayPhotos[targetIndex];
                        setActivePhotoPath(nextPhoto.Path);
                        setActivePhotoDebounced(nextPhoto);
                        document.getElementById(`thumb-${nextPhoto.Path.replace(/[^a-zA-Z0-9]/g, '-')}`)
                            ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
                    }
                }
            } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                if (displayPhotos.length > 0) {
                    const currentIndex = activePhotoPath ? displayPhotos.findIndex(p => p.Path === activePhotoPath) : -1;
                    const targetIndex = currentIndex - gridColumns;
                    if (targetIndex >= 0) {
                        const prevPhoto = displayPhotos[targetIndex];
                        setActivePhotoPath(prevPhoto.Path);
                        setActivePhotoDebounced(prevPhoto);
                        document.getElementById(`thumb-${prevPhoto.Path.replace(/[^a-zA-Z0-9]/g, '-')}`)
                            ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
                    }
                }
            } else if (e.key >= '1' && e.key <= '5') {
                if (activePhotoPath) {
                    const star = parseInt(e.key, 10);
                    const current = ratings[activePhotoPath] || 0;
                    const newRating = current === star ? 0 : star;
                    setRatings(prev => ({ ...prev, [activePhotoPath]: newRating }));
                    SetPhotoRating(activePhotoPath, newRating).catch(err =>
                        console.error('Failed to save rating:', err)
                    );
                }
            }
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [activePhotoPath, displayPhotos, ratings, setActivePhotoDebounced, gridColumns, handleToggleSelection]);

    const handleOpenFolder = async () => {
        try {
            const dir = await SelectDirectory();
            if (dir) {
                loadDirectory(dir);
            }
        } catch (e) {
            console.error(e);
        }
    };

    // Update state in place instead of reloading the folder: a reload drops the trim
    // points of files that failed, so a retry would export the untrimmed video.
    const handleExportComplete = (paths: string[]) => {
        if (paths.length === 0) return;
        setExportedPaths(prev => new Set([...prev, ...paths]));
        setSelectedPaths(prev => {
            const next = new Set(prev);
            paths.forEach(p => next.delete(p));
            return next;
        });
        setExportSuccess(`Exported ${paths.length} ${paths.length === 1 ? 'item' : 'items'}`);
        setTimeout(() => setExportSuccess(null), 3000);
    };

    const handleThemeChange = (newTheme: string) => {
        setTheme(newTheme);
    };

    const listenForVideoLengths = () => {
        EventsOn('video-duration-ready', (data: any) => {
            const { path, duration } = data;
            const setLength = (list: appModel.Photo[]) => list.map(p =>
                p.Path === path ? appModel.Photo.createFrom({ ...p, Duration: duration }) : p
            );
            scanPhotosRef.current = setLength(scanPhotosRef.current);
            setPhotos(setLength);
        });
        EventsOn('video-duration-complete', () => {
            EventsOff('video-duration-ready');
            EventsOff('video-duration-complete');
        });
    };

    // Creates the thumbnails of the open folder and shows them. A newer call replaces an
    // older one, in the backend too, so it has to include what the older one had left.
    const loadThumbnails = async (missing: appModel.Photo[]) => {
        const folder = loadSeqRef.current;
        const seq = ++thumbSeqRef.current;
        const isNewest = () => folder === loadSeqRef.current && seq === thumbSeqRef.current;

        EventsOff('thumb-progress');
        EventsOn('thumb-progress', (data: any) => {
            if (isNewest()) setThumbProgress(data);
        });
        try {
            const thumbPhotos = await PreloadThumbnailsForPhotos(missing);
            // Thumbnails of a replaced call are still good, unless another folder is open.
            if (folder === loadSeqRef.current && thumbPhotos && thumbPhotos.length > 0) {
                // Take only the thumbnails. The list may have changed meanwhile: video
                // lengths, trims, the order, or another folder.
                const thumbs = new Map(thumbPhotos.map(p => [p.Path, p.ThumbnailPath]));
                const addThumbs = (list: appModel.Photo[]) => list.map(p =>
                    thumbs.get(p.Path) ? appModel.Photo.createFrom({ ...p, ThumbnailPath: thumbs.get(p.Path) }) : p
                );
                scanPhotosRef.current = addThumbs(scanPhotosRef.current);
                setPhotos(addThumbs);
            }
        } catch (e) {
            console.error('Thumbnail preload failed:', e);
        } finally {
            // These belong to the newer call if there is one.
            if (isNewest()) {
                EventsOff('thumb-progress');
                setThumbProgress(null);
            }
        }
    };

    // On the first start, FFmpeg is still being downloaded while a folder can be open
    // already. Its videos then have neither a thumbnail nor a length.
    const handleFFmpegReady = useEffectEvent(() => {
        listenForVideoLengths();
        const missing = scanPhotosRef.current.filter(p => !p.ThumbnailPath);
        if (missing.length > 0) loadThumbnails(missing);
    });
    useEffect(() => {
        const offReady = EventsOn('ffmpeg-ready', handleFFmpegReady);
        const offFailed = EventsOn('ffmpeg-failed', () => setVideoToolsMissing(true));
        return () => { offReady(); offFailed(); };
    }, []);

    // The open folder may be among the imports that got a new place.
    const handleImportsMoved = (moves: appTypes.ImportsFolderMove[]) => {
        const move = moves.find(m => currentDir === m.from
            || currentDir.startsWith(`${m.from}/`) || currentDir.startsWith(`${m.from}\\`));
        if (move) void loadDirectory(move.to + currentDir.slice(move.from.length));
    };

    const loadDirectory = async (dir: string) => {
        // Clean up previous scan events
        cleanupScanEvents();
        EventsOff('video-duration-ready');
        EventsOff('video-duration-complete');
        setLoading(true);
        setCurrentDir(dir);
        setDedupeNotice(null); // it is about the previous folder
        setThumbProgress(null);
        setScanNotice(null);
        scanPhotosRef.current = [];

        const seq = ++loadSeqRef.current;
        const isStale = () => seq !== loadSeqRef.current;
        // Also unlike the ids of the page before a reload, whose scan may still run.
        const scanId = `${Date.now()}-${seq}`;

        try {
            // Subscribe to streaming events BEFORE calling ScanDirectory
            // (events fire during the RPC call as batches are found)
            const unsubBatch = EventsOn('scan-batch', (data: any) => {
                if (data?.scanId !== scanId) return;
                appendScanBatch(data.photos);
            });
            const unsubComplete = EventsOn('scan-complete', (data: any) => {
                if (data?.scanId !== scanId) return;
                console.log(`[scan] complete: ${data.total} photos`);
                if (data.unreadable > 0) {
                    setScanNotice(`${data.unreadable} ${data.unreadable === 1 ? 'folder or file' : 'folders or files'} could not be read and ${data.unreadable === 1 ? 'is' : 'are'} not shown.`);
                }
            });
            scanUnsubRef.current = [unsubBatch, unsubComplete];

            // Phase 1: Quick scan — first batch returns immediately
            const firstBatch = await ScanDirectory(dir, scanId);
            if (isStale()) return;
            const wrappedFirst = (firstBatch || []).map((p: any) => appModel.Photo.createFrom(p));

            // Merge first batch into accumulator
            scanPhotosRef.current = [...scanPhotosRef.current, ...wrappedFirst];
            // Force immediate flush (don't wait for rAF)
            setPhotos([...scanPhotosRef.current]);

            listenForVideoLengths();

            const exportedStatus = await GetExportedStatus(dir);
            if (isStale()) return;
            setExportedPaths(new Set(Object.keys(exportedStatus || {})));

            if (scanPhotosRef.current.length > 0) {
                setActivePhoto(scanPhotosRef.current[0]);
                setActivePhotoPath(scanPhotosRef.current[0].Path);
            } else {
                setActivePhoto(null);
                setActivePhotoPath('');
            }

            // Restore persisted selections from previous session
            try {
                const savedSelections = await GetSelections(dir);
                if (isStale()) return;
                setSelectedPaths(new Set(Object.keys(savedSelections || {})));
            } catch {
                if (!isStale()) setSelectedPaths(new Set());
            }
            if (isStale()) return;

            setDuplicateGroups([]);
            setDedupCompleted(false);
            setDuplicatePlan(null);
            setDuplicateUndoCount(0);

            // Load star ratings
            try {
                const dirRatings = await GetRatingsForDirectory(dir);
                if (isStale()) return;
                setRatings(dirRatings || {});
            } catch {
                if (!isStale()) setRatings({});
            }
            if (isStale()) return;

            // Auto-detect existing dedup results
            try {
                const status = await CheckDedupStatus(dir);
                if (isStale()) return;
                setDuplicateUndoCount(status?.undoCount || 0);
                if (status && status.hasDuplicates && status.duplicates) {
                    setDuplicateGroups([status.duplicates]);
                    setDedupCompleted(true);
                }
            } catch {
                // No dedup results found, that's fine
            }

            // A failed call above is caught on the spot, so check once more.
            if (isStale()) return;
            setLoading(false);

            // Phase 2: Preload thumbnails using already-scanned photos (no re-scan!)
            await loadThumbnails(scanPhotosRef.current);
        } catch (e) {
            // The backend rejects a scan that a newer one has replaced.
            if (isStale()) return;
            console.error(e);
            setLoading(false);
        }
    };

    // The backend rejects before emitting any event when analysis cannot start,
    // so the modal has to be told or it would wait forever.
    const handleAnalysisStartError = (err: unknown) => {
        console.error('[ai] analysis failed to start:', err);
        setAiStartError(err instanceof Error ? err.message : String(err));
        setIsAnalyzing(false);
    };

    const handleReanalyze = (forgetPeople: boolean) => {
        setConfirmReanalyze(false);
        if (!currentDir) return;
        console.debug('[ai] analyzing from scratch', { forgetPeople });
        setAiStartError(null); setAiRunId(id => id + 1);
        setIsAnalyzing(true);
        setAiPanelVisible(true);
        setShowAIModal(true);
        ClearAIData(currentDir, forgetPeople).then(() => {
            // Only now, because everything is still there if clearing failed.
            setAiScores({});
            setAiClusters([]);
            setAiHiddenPeople([]);
            return RunAIAnalysis(currentDir);
        }).catch(handleAnalysisStartError);
    };

    // Runs one duplicate operation behind the progress overlay. Failures go to an
    // in-app notice because alert() does nothing in the macOS webview.
    const runDuplicateOperation = async (failureLabel: string, operation: () => Promise<void>) => {
        setIsDeduplicating(true);
        setDedupeProgress(null);
        setDedupeNotice(null);
        try {
            await operation();
        } catch (e) {
            console.error(failureLabel, e);
            if (!String(e).includes('context canceled')) {
                setDedupeNotice(`${failureLabel}: ${e}`);
            }
        } finally {
            setIsDeduplicating(false);
            setDedupeProgress(null);
            setEta(null);
            phaseStartRef.current = null;
        }
    };

    const handleDeduplicate = () => {
        if (!currentDir) return;
        return runDuplicateOperation('Finding duplicates failed', async () => {
            const result = await FindDuplicates(currentDir, 8);
            // Show photos by date taken. Files that were not compared, such as videos, go last.
            const order = new Map((result.uniquePhotos || []).map((p, i) => [p.Path, i]));
            const rank = (p: appModel.Photo) => order.get(p.Path) ?? order.size;
            setPhotos(prev => [...prev].sort((a, b) => rank(a) - rank(b)));

            const skipped = result.notCompared;
            const note = skipped > 0 ? `${skipped} photo${skipped !== 1 ? 's' : ''} could not be compared.` : '';
            setNotComparedNote(note);
            if (result.duplicateGroups && result.duplicateGroups.length > 0) {
                setDuplicatePlan(result.duplicateGroups);
            } else {
                setDedupeNotice(`No duplicates found. No files were moved. ${note}`.trim());
            }
        });
    };

    const handleConfirmMoveDuplicates = () => {
        if (!duplicatePlan) return;
        const shots = duplicatePlan.flatMap(g => g.duplicates);
        const planned = shots.flatMap(shot => shot.files);
        // Everything the dialog listed, including the edit files that go with a photo.
        const paths = shots.flatMap(shot => [...shot.files.map(f => f.Path), ...shot.sidecars]);
        setDuplicatePlan(null);
        return runDuplicateOperation('Moving duplicates failed', async () => {
            const result = await MoveDuplicates(currentDir, paths);
            const newPaths = new Map(result.moved.map(m => [m.originalPath, m.movedPath]));
            const movedPhotos = planned
                .filter(p => newPaths.has(p.Path))
                .map(p => appModel.Photo.createFrom({ ...p, Path: newPaths.get(p.Path) }));

            if (result.moved.length > 0) setDuplicateUndoCount(result.moved.length);
            if (movedPhotos.length > 0) {
                const remaining = photos.filter(p => !newPaths.has(p.Path));
                setPhotos(remaining);
                setDuplicateGroups(prev => [...prev, movedPhotos]);
                setDedupCompleted(true);
                if (newPaths.has(activePhotoPath)) {
                    setActivePhoto(remaining[0] || null);
                    setActivePhotoPath(remaining[0]?.Path || '');
                }
            }

            const parts = [`Moved ${result.moved.length} of ${paths.length} files.`];
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be moved: ${result.errors[0]}`);
            if (result.moved.length > 0) parts.push('Use Undo Last Move in the sidebar to put them back.');
            setDedupeNotice(parts.join(' '));
        });
    };

    const handleUndoDuplicateMove = () => {
        if (!currentDir) return;
        return runDuplicateOperation('Undo failed', async () => {
            const result = await UndoDuplicateMove(currentDir);
            // Not awaited: the reload also builds thumbnails, which should not hold up the overlay.
            void loadDirectory(currentDir);

            const parts = [`Restored ${result.restored} file${result.restored !== 1 ? 's' : ''}.`];
            if (result.renamed.length > 0) parts.push(`${result.renamed.length} got a new name because the original name was taken.`);
            if (result.missing.length > 0) parts.push(`${result.missing.length} were no longer in the duplicates folder.`);
            if (result.cancelled) parts.push('You cancelled the rest.');
            if (result.errors.length > 0) parts.push(`${result.errors.length} could not be restored: ${result.errors[0]}`);
            setDedupeNotice(parts.join(' '));
        });
    };

    const handleCancelDeduplicate = () => {
        CancelDeduplicate();
        // We do not set isDeduplicating to false here immediately,
        // we let the running operation's promise resolve/reject to finish cleanup.
    };

    const handlePhotoClick = (photo: appModel.Photo) => {
        setActivePhotoPath(photo.Path);
        setActivePhoto(photo);
    };

    const handleRatingChange = useCallback(async (path: string, rating: number) => {
        setRatings(prev => ({ ...prev, [path]: rating }));
        try {
            await SetPhotoRating(path, rating);
        } catch (e) {
            console.error('Failed to save rating:', e);
        }
    }, []);

    const handleTrimChange = useCallback((path: string, start: number, end: number) => {
        setPhotos(prev => prev.map(p => p.Path === path ? appModel.Photo.createFrom({ ...p, TrimStart: start, TrimEnd: end }) : p));
        setActivePhoto(prev => (prev?.Path === path) ? appModel.Photo.createFrom({ ...prev, TrimStart: start, TrimEnd: end }) : prev);
    }, []);

    // Load face detections when the active photo or the people change
    useEffect(() => {
        if (!activePhotoPath) {
            setActivePhotoDetections([]);
            return;
        }
        let stale = false;
        GetPhotoAIScore(activePhotoPath).then(result => {
            if (!stale) setActivePhotoDetections(result?.detections || []);
        }).catch(err => {
            console.warn('[ai] failed to load faces:', err);
            if (!stale) setActivePhotoDetections([]);
        });
        return () => { stale = true; };
    }, [activePhotoPath, finishedAnalyses]);

    // Filtering by a person who is hidden or gone would leave an empty grid.
    const viewerFaces = useMemo(() => activePhotoDetections.map(face => ({
        ...face,
        clusterId: aiClusters.some(c => c.id === face.clusterId) ? face.clusterId : undefined,
    })), [activePhotoDetections, aiClusters]);

    return (
        <div id="App" className="app-container" data-theme={theme}>
            <div className="titlebar" />

            {/* FULL SCREEN DEDUPE MODAL OVERLAY */}
            {isDeduplicating && (
                <div className="dedupe-progress-overlay glass-panel flex flex-col items-center justify-center p-4 rounded-none border-0"
                     role="dialog" aria-modal="true" aria-label="Finding duplicates"
                     style={{ position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, zIndex: 9999 }}>

                    {/* Animated scanner */}
                    <div className="scanner-animation">
                        <div className="scanner-beam"></div>
                    </div>

                    {/* Stage message with pulsing indicator */}
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                        <div style={{
                            width: 8, height: 8, borderRadius: '50%',
                            background: 'var(--accent)',
                            animation: 'pulse 1.5s ease-in-out infinite',
                        }} />
                        <h2 style={{
                            color: 'var(--text-primary)',
                            fontSize: '1.1rem',
                            fontWeight: 600,
                            margin: 0,
                        }}>
                            {dedupeProgress?.message || 'Preparing...'}
                        </h2>
                    </div>

                    {/* Progress bar */}
                    {dedupeProgress && dedupeProgress.total > 0 && (
                        <>
                            <div className="progress-bar-container-large">
                                <div className="progress-bar-fill-large" style={{
                                    width: `${Math.min(100, (dedupeProgress.current / dedupeProgress.total) * 100)}%`,
                                    transition: 'width 0.3s ease-out',
                                }} />
                            </div>
                            <p style={{ color: 'var(--text-secondary)', fontSize: '0.8rem', margin: '6px 0 0' }}>
                                {dedupeProgress.current} / {dedupeProgress.total}
                            </p>
                        </>
                    )}

                    {/* Elapsed time + ETA */}
                    <p style={{ color: 'var(--text-muted, var(--text-secondary))', fontSize: '0.75rem', margin: '4px 0 16px', fontStyle: 'italic' }}>
                        {elapsedTime}{eta ? ` · ${eta}` : ''}
                    </p>

                    <button className="btn btn-primary" style={{ backgroundColor: 'var(--danger)', borderColor: 'var(--danger)', padding: '8px 24px' }} onClick={handleCancelDeduplicate}>
                        Cancel
                    </button>
                </div>
            )}

            <Sidebar
                currentDir={currentDir}
                photosCount={photos.length}
                selectedCount={selectedPaths.size}
                onOpenFolder={handleOpenFolder}
                onLoadDir={loadDirectory}
                onDeduplicate={handleDeduplicate}
                duplicateUndoCount={duplicateUndoCount}
                onUndoDuplicateMove={handleUndoDuplicateMove}
                isDeduplicating={isDeduplicating}
                photos={photos}
                selectedPaths={selectedPaths}
                onExportComplete={handleExportComplete}
                theme={theme}
                onThemeChange={handleThemeChange}
                dedupCompleted={dedupCompleted}
                duplicateCount={duplicateGroups.reduce((acc, g) => acc + g.length, 0)}
                onOpenSettings={() => setSettingsOpen(true)}
                onOpenAbout={() => setAboutOpen(true)}
                onOpenHelp={() => setHelpOpen(true)}
                onOpenCloud={() => setCloudOpen(true)}
                onOpenDeviceImport={() => setDeviceImportOpen(true)}
                probe={probe}
                aiEnabled={aiEnabled}
                isAnalyzing={isAnalyzing}
                onAnalyze={() => {
                    if (!currentDir) return;
                    setAiStartError(null); setAiRunId(id => id + 1);
                    setIsAnalyzing(true);
                    setAiPanelVisible(true);
                    setShowAIModal(true);
                    RunAIAnalysis(currentDir).catch(handleAnalysisStartError);
                }}
                aiPanelVisible={aiPanelVisible}
                onToggleAIPanel={() => setAiPanelVisible(prev => !prev)}
                hasAIScores={Object.keys(aiScores).length > 0}
                onReanalyze={() => { if (!isAnalyzing) setConfirmReanalyze(true); }}
            />

            <div
                className="main-content"
                style={{
                    position: 'relative',
                    marginRight: aiPanelVisible ? 300 : 0,
                    transition: 'margin-right 200ms ease-out',
                }}
            >
                <Grid
                    photos={displayPhotos}
                    duplicateGroups={duplicateGroups}
                    selectedPaths={selectedPaths}
                    exportedPaths={exportedPaths}
                    activePhotoPath={activePhotoPath}
                    onPhotoClick={handlePhotoClick}
                    ratings={ratings}
                    onRatingChange={handleRatingChange}
                    onColumnsChange={setGridColumns}
                    aiScores={aiScores}
                />

                <Viewer
                    photo={activePhoto}
                    onTrimChange={handleTrimChange}
                    isSelected={selectedPaths.has(activePhotoPath || '')}
                    faceDetections={viewerFaces}
                    aiPanelVisible={aiPanelVisible}
                    onFaceClick={(clusterId) => {
                        setAiFaceFilter([clusterId]);
                        setAiPanelVisible(true);
                    }}
                />
            </div>

            <AIPanel
                visible={aiPanelVisible}
                onClose={() => setAiPanelVisible(false)}
                activePhotoPath={activePhotoPath}
                currentDir={currentDir}
                analysisProgress={aiProgress}
                isAnalyzing={isAnalyzing}
                clusters={aiClusters.map(toPanelPerson)}
                hiddenPeople={aiHiddenPeople.map(toPanelPerson)}
                aiScores={aiScores}
                faceFilter={aiFaceFilter}
                onFilterByFace={setAiFaceFilter}
                onPeopleChanged={() => setFinishedAnalyses(n => n + 1)}
                onSortByScore={setAiSortByScore}
                onMinQuality={setAiMinQuality}
                onHasFacesFilter={setAiHasFaces}
                providerName={aiProviderName}
                providerReady={aiProviderReady}
                onOpenSettings={() => setSettingsOpen(true)}
                onReanalyze={() => { if (!isAnalyzing) setConfirmReanalyze(true); }}
            />

            <BottomBar
                photoCount={photos.length}
                selectedCount={selectedPaths.size}
                loading={loading}
                thumbProgress={thumbProgress}
                sysMetrics={sysMetrics}
                vlmStatus={vlmStatus}
                onVLMClick={() => setAiPanelVisible(true)}
            />

            {/* Export Success Toast overlay */}
            {exportSuccess && (
                <div className="export-toast">
                    {exportSuccess}
                </div>
            )}

            {dedupeNotice && (
                <div className="dedupe-notice" role="status">
                    <span>{dedupeNotice}</span>
                    <button className="btn" onClick={() => setDedupeNotice(null)}>Dismiss</button>
                </div>
            )}

            {confirmReanalyze && (
                <ReanalyzeModal
                    photoCount={photos.filter(p => !p.IsVideo).length}
                    onConfirm={handleReanalyze}
                    onClose={() => setConfirmReanalyze(false)}
                />
            )}

            {scanNotice && (
                <div className="dedupe-notice" role="status">
                    <span>{scanNotice}</span>
                    <button className="btn" onClick={() => setScanNotice(null)}>Dismiss</button>
                </div>
            )}

            {videoToolsMissing && photos.some(p => p.IsVideo) && (
                <div className="dedupe-notice" role="status">
                    <span>CullSnap could not set up its video tools, so videos are shown without a picture or length. It tries again at the next start.</span>
                    <button className="btn" onClick={() => setVideoToolsMissing(false)}>Dismiss</button>
                </div>
            )}

            {duplicatePlan && (
                <DuplicateReviewModal
                    groups={duplicatePlan}
                    selectedPaths={selectedPaths}
                    ratings={ratings}
                    note={notComparedNote}
                    onConfirm={handleConfirmMoveDuplicates}
                    onCancel={() => setDuplicatePlan(null)}
                />
            )}

            {settingsOpen && <SettingsModal onClose={() => { setSettingsOpen(false); refreshAIStatus(); setFinishedAnalyses(n => n + 1); }} setShowAIOnboarding={setShowAIOnboarding} aiOnboardingOpen={showAIOnboarding} />}
            {aboutOpen && <AboutModal onClose={() => setAboutOpen(false)} />}
            {helpOpen && <HelpModal onClose={() => setHelpOpen(false)} />}
            {cloudOpen && <CloudSourceModal onClose={() => setCloudOpen(false)} onLoadDir={loadDirectory} />}
            {deviceImportOpen && <DeviceImportModal onClose={() => setDeviceImportOpen(false)} onLoadDir={loadDirectory} probe={probe} />}
            <ImportsMoveModal onShowFolder={dir => void OpenFolderInFinder(dir)} onMoved={handleImportsMoved} />
            {whatsNewOpen && <WhatsNewModal onClose={() => setWhatsNewOpen(false)} />}

            {/* Device auto-detect toast */}
            {deviceToast && (
                <div style={{
                    position: 'fixed',
                    bottom: 40,
                    right: 20,
                    zIndex: 10000,
                    background: 'rgba(30, 30, 40, 0.95)',
                    backdropFilter: 'blur(12px)',
                    border: '1px solid rgba(129, 140, 248, 0.3)',
                    borderRadius: 12,
                    padding: '12px 16px',
                    display: 'flex',
                    alignItems: 'center',
                    gap: 12,
                    boxShadow: '0 8px 32px rgba(0,0,0,0.4)',
                    maxWidth: 360,
                }}>
                    <div style={{
                        width: 36, height: 36, borderRadius: '50%',
                        background: 'rgba(129, 140, 248, 0.15)',
                        display: 'flex', alignItems: 'center', justifyContent: 'center',
                        flexShrink: 0,
                    }}>
                        <span style={{ fontSize: '1.1rem' }}>&#128241;</span>
                    </div>
                    <div style={{ flex: 1 }}>
                        <div style={{ fontWeight: 600, fontSize: '0.85rem', color: 'var(--text-primary, #fff)' }}>
                            {deviceToast.name} connected
                        </div>
                        <div style={{ fontSize: '0.72rem', color: 'var(--text-secondary, #aaa)', marginTop: 2 }}>
                            Import photos directly to CullSnap
                        </div>
                    </div>
                    <div style={{ display: 'flex', gap: 6, flexShrink: 0 }}>
                        <button
                            className="btn btn-gradient"
                            style={{ fontSize: '0.72rem', padding: '4px 10px' }}
                            onClick={() => { setDeviceToast(null); setDeviceImportOpen(true); }}
                        >
                            Import
                        </button>
                        <button
                            className="btn"
                            style={{ fontSize: '0.72rem', padding: '4px 8px' }}
                            onClick={() => setDeviceToast(null)}
                        >
                            Dismiss
                        </button>
                    </div>
                </div>
            )}

            <AIProgressModal
                key={aiRunId}
                visible={showAIModal}
                startError={aiStartError}
                onClose={() => setShowAIModal(false)}
                onComplete={() => { refreshAIStatus(); }}
            />

            <AIOnboardingModal visible={showAIOnboarding} onClose={() => setShowAIOnboarding(false)} />

            <UpdateToast />
        </div>
    );
}

export default App;
