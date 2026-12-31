import { useCallback, useMemo, useState } from 'react';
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
import AIPanel from './components/AIPanel';
import { BottomBar } from './components/BottomBar';
import { DeviceToast } from './components/DeviceToast';
import { DuplicateProgress } from './components/DuplicateProgress';
import { Notice } from './components/Notice';
import type { storage } from '../wailsjs/go/models';
import { useAIResults } from './hooks/useAIResults';
import { useAIRun } from './hooks/useAIRun';
import { useBackendEvent } from './hooks/useBackendEvent';
import { useDialogs } from './hooks/useDialogs';
import { useExportToast } from './hooks/useExportToast';
import { usePhotoFilters } from './hooks/usePhotoFilters';
import { useShoot } from './hooks/useShoot';
import { useShortcuts } from './hooks/useShortcuts';
import { useStartup } from './hooks/useStartup';
import { useTheme } from './hooks/useTheme';
import { mediaURL } from './mediaURL';
import { filterPhotos } from './photoFilters';

function App() {
    const [theme, setTheme] = useTheme();
    const [gridColumns, setGridColumns] = useState(1);
    const [aiPanelVisible, setAiPanelVisible] = useState(false);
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
    const ai = useAIRun(currentDir, () => setAiPanelVisible(true), results.clear);
    const displayPhotos = useMemo(() => filterPhotos(photos, results.scores, results.people, filters),
        [photos, results.scores, results.people, filters]);

    const toPanelPerson = (c: storage.FaceCluster) => ({
        id: c.id,
        label: c.label,
        count: c.photoCount,
        thumbnail: mediaURL(photos.find(p => p.Path === c.representativePath)?.ThumbnailPath || c.representativePath),
    });

    const toggleAIPanel = () => setAiPanelVisible(prev => !prev);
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
        move: direction => active.step(displayPhotos, direction, gridColumns),
    });

    // Update state in place instead of reloading the folder: a reload drops the trim
    // points of files that failed, so a retry would export the untrimmed video.
    const handleExportComplete = (paths: string[]) => {
        if (paths.length === 0) return;
        marks.markExported(paths);
        exportToast.announce(paths.length);
    };

    return (
        <div id="App" className="app-container">
            <div className="titlebar" />

            {duplicates.isRunning && (
                <DuplicateProgress
                    progress={duplicates.progress}
                    elapsed={duplicates.elapsed}
                    timeLeft={duplicates.timeLeft}
                    onCancel={duplicates.cancel}
                />
            )}

            <Sidebar
                currentDir={currentDir}
                photosCount={photos.length}
                selectedCount={selectedPaths.size}
                onOpenFolder={chooseFolder}
                onLoadDir={openFolder}
                onDeduplicate={duplicates.find}
                duplicateUndoCount={duplicates.undoCount}
                onUndoDuplicateMove={() => duplicates.undo(openFolder)}
                isDeduplicating={duplicates.isRunning}
                photos={photos}
                selectedPaths={selectedPaths}
                onExportComplete={handleExportComplete}
                theme={theme}
                onThemeChange={setTheme}
                dedupCompleted={duplicates.completed}
                duplicateCount={duplicates.groups.reduce((acc, g) => acc + g.length, 0)}
                onOpenSettings={openSettings}
                onOpenAbout={() => showDialog('about')}
                onOpenHelp={() => showDialog('help')}
                onOpenCloud={() => showDialog('cloud')}
                onOpenDeviceImport={() => showDialog('deviceImport')}
                probe={probe}
                aiEnabled={ai.enabled}
                isAnalyzing={ai.isAnalyzing}
                onAnalyze={ai.start}
                aiPanelVisible={aiPanelVisible}
                onToggleAIPanel={toggleAIPanel}
                hasAIScores={Object.keys(results.scores).length > 0}
                onReanalyze={confirmReanalyze}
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
                    duplicateGroups={duplicates.groups}
                    selectedPaths={selectedPaths}
                    exportedPaths={marks.exported}
                    activePhotoPath={activePhotoPath}
                    onPhotoClick={active.show}
                    ratings={ratings}
                    onRatingChange={marks.setRating}
                    onColumnsChange={setGridColumns}
                    aiScores={results.scores}
                />

                <Viewer
                    photo={active.photo}
                    onTrimChange={trim}
                    isSelected={selectedPaths.has(activePhotoPath || '')}
                    faceDetections={results.faces}
                    aiPanelVisible={aiPanelVisible}
                    onFaceClick={(clusterId) => {
                        photoFilters.setPeople([clusterId]);
                        setAiPanelVisible(true);
                    }}
                />
            </div>

            <AIPanel
                visible={aiPanelVisible}
                onClose={() => setAiPanelVisible(false)}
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

            <BottomBar
                photoCount={photos.length}
                selectedCount={selectedPaths.size}
                loading={folder.loading}
                thumbProgress={folder.thumbProgress}
                vlmStatus={ai.vlmStatus}
                onVLMClick={() => setAiPanelVisible(true)}
            />

            {exportToast.message && (
                <div className="export-toast">
                    {exportToast.message}
                </div>
            )}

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
