import { useCallback, useMemo, useRef, useState } from 'react';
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
import AIPanel from './components/AIPanel';
import { BottomBar } from './components/BottomBar';
import { DeviceToast } from './components/DeviceToast';
import { DuplicateProgress } from './components/DuplicateProgress';
import { Notice } from './components/Notice';
import { ExportFailuresModal } from './components/ExportFailuresModal';
import { ExportNameDialog } from './components/ExportNameDialog';
import type { storage } from '../wailsjs/go/models';
import { useAIResults } from './hooks/useAIResults';
import { useAIRun } from './hooks/useAIRun';
import { useBackendEvent } from './hooks/useBackendEvent';
import { useDialogs } from './hooks/useDialogs';
import { useExport } from './hooks/useExport';
import { useExportToast } from './hooks/useExportToast';
import { usePhotoFilters } from './hooks/usePhotoFilters';
import { useShoot } from './hooks/useShoot';
import { useShootEntry } from './hooks/useShootEntry';
import { useShortcuts } from './hooks/useShortcuts';
import { useStartup } from './hooks/useStartup';
import { useTheme } from './hooks/useTheme';
import { mediaURL } from './mediaURL';
import { baseName } from './paths';
import { filterPhotos } from './photoFilters';
import type { ShootEntry } from './shootEntries';
import type { View } from './shell/layout';
import { Shell } from './shell/Shell';
import { SourceList } from './shell/SourceList';
import { Toolbar } from './shell/Toolbar';
import { useLayout } from './shell/useLayout';
import { Button } from './ui/Button/Button';
import { Layers, Sparkles, Undo2 } from 'lucide-react';

function App() {
    const [theme, setTheme] = useTheme();
    const [gridColumns, setGridColumns] = useState(1);
    const { layout, setView, resize, toggleSidebar, toggleInspector, showInspector, hideInspector, togglePanels } = useLayout();
    const aiPanelVisible = !layout.hidden.inspector;
    const dialogs = useDialogs();
    const { show: showDialog } = dialogs;
    const { probe } = useStartup(useCallback(() => showDialog('whatsNew'), [showDialog]));
    const exportToast = useExportToast();

    const { folder, marks, active, duplicates, openFolder, chooseFolder, followMoves, showInFileManager, trim } = useShoot();
    const { dir: currentDir, photos } = folder;
    const { picked: selectedPaths, ratings } = marks;
    const { path: activePhotoPath } = active;

    const photoFilters = usePhotoFilters();
    const { filters } = photoFilters;
    const results = useAIResults(currentDir, activePhotoPath, photoFilters.keepPeople);
    const ai = useAIRun(currentDir, showInspector, results.clear);
    const moved = useMemo(() => duplicates.groups.flat(), [duplicates.groups]);
    const shootMarks = { picked: selectedPaths, ratings, exported: marks.exported };
    const shoot = useShootEntry(folder.photosDir, photos, moved, shootMarks, activePhotoPath);
    const displayPhotos = filterPhotos(shoot.photos, results.scores, results.people, filters);

    // Escape goes back to the grid only if the photo was opened from there.
    const cameFromGrid = useRef(false);
    const changeView = (view: View) => {
        cameFromGrid.current = false;
        setView(view);
    };
    const openPhoto = () => {
        if (layout.view !== 'grid' || !activePhotoPath) return;
        cameFromGrid.current = true;
        setView('cull');
    };

    const selectEntry = (entry: ShootEntry) => {
        const list = shoot.select(entry);
        if (list.length > 0 && !list.some(p => p.Path === activePhotoPath)) active.show(list[0]);
    };

    const toPanelPerson = (c: storage.FaceCluster) => ({
        id: c.id,
        label: c.label,
        count: c.photoCount,
        thumbnail: mediaURL(photos.find(p => p.Path === c.representativePath)?.ThumbnailPath || c.representativePath),
    });

    const toggleAIPanel = toggleInspector;
    const openSettings = () => showDialog('settings');
    const confirmReanalyze = () => { if (!ai.isAnalyzing) showDialog('reanalyze'); };

    // Menu bar event listeners
    useBackendEvent('menu:settings', openSettings);
    useBackendEvent('menu:ai-panel', toggleAIPanel);

    useShortcuts({
        openSettings,
        toggleAIPanel,
        togglePick: () => { if (activePhotoPath) void marks.togglePick(activePhotoPath); },
        rate: stars => { if (activePhotoPath) void marks.rate(activePhotoPath, stars); },
        clearRating: () => { if (activePhotoPath) void marks.setRating(activePhotoPath, 0); },
        move: direction => active.step(displayPhotos, direction, gridColumns),
        toggleSidebar,
        togglePanels,
        showGrid: () => changeView('grid'),
        showCull: () => changeView('cull'),
        open: openPhoto,
        back: () => { if (cameFromGrid.current) changeView('grid'); },
    });

    // Update state in place instead of reloading the folder: a reload drops the trim
    // points of files that failed, so a retry would export the untrimmed video.
    const handleExportComplete = (paths: string[]) => {
        if (paths.length === 0) return;
        marks.markExported(paths);
        exportToast.announce(paths.length);
    };
    const exporting = useExport(() => photos.filter(p => selectedPaths.has(p.Path)), handleExportComplete);

    const entry = (id: ShootEntry, label: string, onSelect = () => selectEntry(id)) =>
        ({
            id, label, current: shoot.entry === id, onSelect,
            // No search has been made yet, so "0" would claim there are none.
            count: id === 'similar' && !duplicates.completed ? undefined : shoot.count(id),
        });
    const entries = [
        entry('all', 'All'),
        entry('picked', 'Picked'),
        entry('unreviewed', 'Unreviewed'),
        // Without a result there is nothing to show yet, so this starts the search.
        entry('similar', 'Similar shots', () => {
            if (duplicates.completed) selectEntry('similar');
            else if (!duplicates.isRunning && photos.length > 0) void duplicates.find();
        }),
    ];
    const emptyText = !currentDir || folder.loading ? undefined : {
        all: photos.length === 0 ? 'No photos in this folder' : 'No photos match the filters',
        picked: 'No picks yet. Press P on a photo to pick it.',
        unreviewed: 'Every photo has been reviewed.',
        similar: 'No similar shots were moved aside.',
    }[shoot.entry];
    const actionIcon = { size: 16, strokeWidth: 1.5 };
    const actions = (
        <>
            {duplicates.completed && (
                <Button kind="quiet" size="small" icon={<Layers {...actionIcon} />} busy={duplicates.isRunning} onClick={() => void duplicates.find()}>
                    Search again
                </Button>
            )}
            {duplicates.undoCount > 0 && (
                <Button kind="quiet" size="small" icon={<Undo2 {...actionIcon} />} busy={duplicates.isRunning} onClick={() => void duplicates.undo(openFolder)}>
                    Undo Last Move
                </Button>
            )}
            {ai.enabled && (
                <Button size="small" icon={<Sparkles {...actionIcon} />} busy={ai.isAnalyzing} disabled={photos.length === 0} onClick={ai.start}>
                    Analyze with AI
                </Button>
            )}
            {ai.enabled && Object.keys(results.scores).length > 0 && !ai.isAnalyzing && (
                <Button kind="quiet" size="small" onClick={confirmReanalyze}>Re-analyze from scratch</Button>
            )}
        </>
    );

    return (
        <div id="App" className="app-container">
            {duplicates.isRunning && (
                <DuplicateProgress
                    progress={duplicates.progress}
                    elapsed={duplicates.elapsed}
                    timeLeft={duplicates.timeLeft}
                    onCancel={duplicates.cancel}
                />
            )}

            <Shell
                // With no folder there is one empty pane, not a grid and a viewer
                // that each say there is nothing.
                layout={currentDir ? layout : { ...layout, view: 'grid' }}
                onResize={resize}
                toolbar={(
                    <Toolbar
                        name={currentDir ? baseName(currentDir) : ''}
                        count={photos.length}
                        onShowFolder={() => showInFileManager(currentDir)}
                        view={layout.view}
                        onView={changeView}
                        sidebarShown={!layout.hidden.sidebar}
                        onToggleSidebar={toggleSidebar}
                        inspectorShown={aiPanelVisible}
                        onToggleInspector={toggleInspector}
                        picked={selectedPaths.size}
                        exporting={exporting.exporting}
                        onExport={() => void exporting.start()}
                    />
                )}
                sidebar={(
                    <SourceList
                        currentDir={currentDir}
                        onOpenDir={dir => void openFolder(dir)}
                        onChooseFolder={chooseFolder}
                        onOpenCloud={() => showDialog('cloud')}
                        onOpenDevice={['darwin', 'windows', 'linux'].includes(probe?.OS ?? '') ? () => showDialog('deviceImport') : undefined}
                        entries={entries}
                        actions={actions}
                        theme={theme}
                        onToggleTheme={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
                        onOpenHelp={() => showDialog('help')}
                        onOpenAbout={() => showDialog('about')}
                        onOpenSettings={openSettings}
                    />
                )}
                grid={(
                    <Grid
                        photos={displayPhotos}
                        duplicateGroups={shoot.entry === 'all' ? duplicates.groups : []}
                        selectedPaths={selectedPaths}
                        exportedPaths={marks.exported}
                        activePhotoPath={activePhotoPath}
                        onPhotoClick={active.show}
                        // The click before it has made the photo current.
                        onPhotoOpen={openPhoto}
                        emptyText={emptyText}
                        onOpenFolder={currentDir ? undefined : chooseFolder}
                        ratings={ratings}
                        onRatingChange={marks.setRating}
                        onColumnsChange={setGridColumns}
                        aiScores={results.scores}
                    />
                )}
                photo={currentDir && (
                    <Viewer
                        photo={active.photo}
                        onTrimChange={trim}
                        isSelected={selectedPaths.has(activePhotoPath || '')}
                        faceDetections={results.faces}
                        aiPanelVisible={aiPanelVisible}
                        onFaceClick={(clusterId) => {
                            photoFilters.setPeople([clusterId]);
                            showInspector();
                        }}
                    />
                )}
                inspector={(
                    <AIPanel
                        visible={aiPanelVisible}
                        onClose={hideInspector}
                        activePhotoPath={activePhotoPath}
                        currentDir={currentDir}
                        analysisProgress={null}
                        isAnalyzing={ai.isAnalyzing}
                        clusters={results.people.map(toPanelPerson)}
                        hiddenPeople={results.hiddenPeople.map(toPanelPerson)}
                        aiScores={results.scores}
                        faceFilter={filters.people}
                        onFilterByFace={photoFilters.setPeople}
                        onPeopleChanged={results.reload}
                        onSortByScore={photoFilters.setSortByScore}
                        onMinQuality={photoFilters.setMinQuality}
                        onHasFacesFilter={photoFilters.setHasFaces}
                        providerName={ai.providerName}
                        providerReady={ai.providerReady}
                        onOpenSettings={openSettings}
                        onReanalyze={confirmReanalyze}
                    />
                )}
            />

            <BottomBar
                photoCount={photos.length}
                selectedCount={selectedPaths.size}
                loading={folder.loading}
                thumbProgress={folder.thumbProgress}
                vlmStatus={ai.vlmStatus}
                onVLMClick={showInspector}
            />

            {exportToast.message && (
                <div className="export-toast">
                    {exportToast.message}
                </div>
            )}

            {exporting.target && (
                <ExportNameDialog
                    folderName={exporting.target.folderName}
                    onChange={exporting.rename}
                    onConfirm={() => void exporting.confirm()}
                    onClose={exporting.cancel}
                />
            )}
            {exporting.problem && <ExportFailuresModal {...exporting.problem} onClose={exporting.dismissProblem} />}

            {dialogs.isOpen('reanalyze') && (
                <ReanalyzeModal
                    photoCount={photos.filter(p => !p.IsVideo).length}
                    onConfirm={forgetPeople => { dialogs.close('reanalyze'); ai.startFromScratch(forgetPeople); }}
                    onClose={() => dialogs.close('reanalyze')}
                />
            )}

            {/* The notices share one place, so they show one at a time. */}
            {marks.problem ? (
                <Notice onDismiss={marks.dismissProblem}>{marks.problem}</Notice>
            ) : duplicates.notice ? (
                <Notice onDismiss={duplicates.dismissNotice}>{duplicates.notice}</Notice>
            ) : folder.unreadable > 0 ? (
                <Notice onDismiss={folder.dismissUnreadable}>
                    {folder.unreadable} {folder.unreadable === 1 ? 'folder or file' : 'folders or files'} could not be read and {folder.unreadable === 1 ? 'is' : 'are'} not shown.
                </Notice>
            ) : folder.videoToolsMissing && photos.some(p => p.IsVideo) && (
                <Notice onDismiss={folder.dismissVideoToolsMissing}>
                    CullSnap could not set up its video tools, so videos are shown without a picture or length. It tries again at the next start.
                </Notice>
            )}

            {duplicates.plan && (
                <DuplicateReviewModal
                    groups={duplicates.plan}
                    selectedPaths={selectedPaths}
                    ratings={ratings}
                    note={duplicates.notComparedNote}
                    onConfirm={duplicates.confirmMove}
                    onCancel={duplicates.cancelPlan}
                />
            )}

            {dialogs.isOpen('settings') && (
                <SettingsModal
                    onClose={() => { dialogs.close('settings'); ai.refreshStatus(); results.reload(); }}
                    setShowAIOnboarding={open => open ? showDialog('aiOnboarding') : dialogs.close('aiOnboarding')}
                    aiOnboardingOpen={dialogs.isOpen('aiOnboarding')}
                />
            )}
            {dialogs.isOpen('about') && <AboutModal onClose={() => dialogs.close('about')} />}
            {dialogs.isOpen('help') && <HelpModal onClose={() => dialogs.close('help')} />}
            {dialogs.isOpen('cloud') && <CloudSourceModal onClose={() => dialogs.close('cloud')} onLoadDir={openFolder} />}
            {dialogs.isOpen('deviceImport') && <DeviceImportModal onClose={() => dialogs.close('deviceImport')} onLoadDir={openFolder} probe={probe} />}
            <ImportsMoveModal onShowFolder={showInFileManager} onMoved={followMoves} />
            {dialogs.isOpen('whatsNew') && <WhatsNewModal onClose={() => dialogs.close('whatsNew')} />}

            <DeviceToast onImport={() => showDialog('deviceImport')} />

            <AIProgressModal
                key={ai.runId}
                visible={ai.progressVisible}
                startError={ai.startError}
                onClose={ai.closeProgress}
                onComplete={ai.refreshStatus}
            />

            <AIOnboardingModal visible={dialogs.isOpen('aiOnboarding')} onClose={() => dialogs.close('aiOnboarding')} />

            <UpdateToast />
        </div>
    );
}

export default App;
