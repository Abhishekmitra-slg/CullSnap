import { useCallback, useMemo, useRef, useState, useLayoutEffect } from 'react';
import { PhotoGrid } from './grid/PhotoGrid';
import { SizeSlider } from './grid/SizeSlider';
import { Viewer } from './components/Viewer';
import { SettingsView } from './settings/SettingsView';
import type { SectionId } from './settings/settings';
import { AddSheet, type AddTab } from './add/AddSheet';
import { CloudResultDialog } from './add/CloudResultDialog';
import { useImports } from './add/useImports';
import { AboutModal } from './components/AboutModal';
import { HelpModal } from './components/HelpModal';
import { ReanalyzeModal } from './components/ReanalyzeModal';
import { ImportsMoveModal } from './components/ImportsMoveModal';
import { DuplicateReviewModal } from './components/DuplicateReviewModal';
import { UpdateToast } from './components/UpdateToast';
import { WhatsNewModal } from './components/WhatsNewModal';
import { AIOnboardingModal } from './components/AIOnboardingModal';
import AIPanel from './components/AIPanel';
import { DeviceToast } from './components/DeviceToast';
import { toast } from './ui/Toast/toast';
import { ToastRegion } from './ui/Toast/ToastRegion';
import { useToast } from './ui/Toast/useToast';
import { RatingFilesNotice } from './components/RatingFilesNotice';
import { SelectionBar } from './components/SelectionBar';
import { ExportFailuresModal } from './components/ExportFailuresModal';
import { SystemStatus } from './components/SystemStatus';
import type { model, storage } from '../wailsjs/go/models';
import { alongText } from './export/alongText';
import { useAIResults } from './hooks/useAIResults';
import { useAIRun } from './hooks/useAIRun';
import { useBackendEvent } from './hooks/useBackendEvent';
import { useDialogs } from './hooks/useDialogs';
import { OpenLog } from '../wailsjs/go/app/App';
import { ExportSheet } from './export/ExportSheet';
import { useExportSheet } from './export/useExportSheet';
import { useModelCheck } from './hooks/useModelCheck';
import { usePhotoFilters } from './hooks/usePhotoFilters';
import { useRatingFiles } from './hooks/useRatingFiles';
import { useShoot } from './hooks/useShoot';
import { useScoreOrder } from './hooks/useScoreOrder';
import { useShootEntry } from './hooks/useShootEntry';
import { useSelection } from './hooks/useSelection';
import { useShortcuts } from './hooks/useShortcuts';
import { useStartup } from './hooks/useStartup';
import { useTheme } from './hooks/useTheme';
import { mediaURL } from './mediaURL';
import { baseName } from './paths';
import { filterPhotos } from './photoFilters';
import type { ShootEntry } from './shootEntries';
import type { View } from './shell/layout';
import { Activity, type JobNote } from './shell/Activity';
import { Shell } from './shell/Shell';
import { SourceList } from './shell/SourceList';
import { StatusLine } from './shell/StatusLine';
import { Toolbar } from './shell/Toolbar';
import { useLayout } from './shell/useLayout';
import { Button } from './ui/Button/Button';
import { KeysHint } from './welcome/KeysHint';
import { useFolderDrop } from './welcome/useFolderDrop';
import { useKeysHint } from './welcome/useKeysHint';
import { Welcome } from './welcome/Welcome';
import { Tabs } from './ui/Tabs/Tabs';
import { Layers, Sparkles, Undo2 } from 'lucide-react';

function App() {
    const { choice: themeChoice, setChoice: setTheme } = useTheme();
    const [gridColumns, setGridColumns] = useState(1);
    const { layout, setView, setCell, stepCell, resize, toggleSidebar, toggleInspector, showInspector, hideInspector, togglePanels } = useLayout();
    const aiPanelVisible = !layout.hidden.inspector;
    const dialogs = useDialogs();
    const { show: showDialog } = dialogs;
    const { probe } = useStartup(useCallback(() => showDialog('whatsNew'), [showDialog]));

    const { folder, marks, active, duplicates, openFolder, chooseFolder, followMoves, showInFileManager, trim } = useShoot();
    const { dir: currentDir, photos } = folder;
    const { picked: selectedPaths, ratings } = marks;
    const { path: activePhotoPath } = active;
    const ratingFiles = useRatingFiles(folder.photosDir, marks.reloadRatings);
    useFolderDrop(dir => void openFolder(dir));
    const keysHint = useKeysHint();
    const imports = useImports(dir => { closeSettings(); void openFolder(dir); });
    const [addTab, setAddTab] = useState<AddTab>('folder');
    const addPhotos = (tab: AddTab) => { setAddTab(tab); showDialog('addPhotos'); };

    const photoFilters = usePhotoFilters();
    const { filters } = photoFilters;
    const results = useAIResults(currentDir, activePhotoPath, photoFilters.keepPeople);
    const ai = useAIRun(currentDir, results.clear);
    const modelCheck = useModelCheck();
    const [settingsSection, setSettingsSection] = useState<SectionId>('general');
    const [inspectorTab, setInspectorTab] = useState('ai');
    // While this folder is analyzed, the order by score is the one from when it was chosen.
    const orderScores = useScoreOrder(
        currentDir, results.loadedDir, results.scores, ai.analyzingDir === currentDir && filters.sortByScore);
    // Photos on their way out of the folder, or back into it, can't be marked or exported.
    const { movingPaths } = duplicates;
    const staying = useMemo(() => photos.filter(p => !movingPaths.has(p.Path)), [photos, movingPaths]);
    const movedGroups = useMemo(
        () => duplicates.groups.map(group => group.filter(p => !movingPaths.has(p.Path))),
        [duplicates.groups, movingPaths]);
    const moved = useMemo(() => movedGroups.flat(), [movedGroups]);
    const shootMarks = { picked: selectedPaths, ratings, exported: marks.exported };
    const shoot = useShootEntry(folder.photosDir, staying, moved, shootMarks, activePhotoPath);
    const displayPhotos = filterPhotos(shoot.photos, results.scores, results.people, filters, orderScores);

    // The current photo can be on its way somewhere, by an undo of what is shown or
    // because the folder was read again during a move. A mark would then be saved
    // for a path that is about to be empty, so the highlight moves on.
    const firstShown = displayPhotos[0] ?? null;
    const activeIsMoving = movingPaths.has(activePhotoPath);
    const showActive = active.show;
    useLayoutEffect(() => {
        if (activeIsMoving) showActive(firstShown);
    }, [activeIsMoving, firstShown, showActive]);

    const shown = displayPhotos.map(p => p.Path);
    const selection = useSelection(activePhotoPath, shown);
    // What the next mark applies to.
    const targets = selection.targets.filter(path => !movingPaths.has(path));
    // Also a single photo that is not the current one, so that what a key marks is seen.
    const several = targets.length > 1 || (targets.length === 1 && targets[0] !== activePhotoPath);
    const pickTargets = () => { if (targets.length > 0) void marks.togglePick(targets); };
    const rateTargets = (stars: number) => { if (targets.length > 0) void marks.rate(targets, stars); };
    const unrateTargets = () => { if (targets.length > 0) void marks.setRating(targets, 0); };

    // What went wrong, or what happened, and has no job of its own to show it.
    useToast(ai.problem ? { title: 'AI analysis', detail: ai.problem, kind: 'error' } : null, ai.dismissProblem);
    useToast(marks.problem ? { title: 'Not saved', detail: marks.problem, kind: 'error' } : null, marks.dismissProblem);
    useToast(duplicates.notice ? {
        title: 'Similar shots', detail: duplicates.notice, kind: duplicates.noticeIsProblem ? 'error' : 'info',
    } : null, duplicates.dismissNotice);
    useToast(folder.unreadable > 0 ? {
        title: 'Some files are not shown',
        detail: `${folder.unreadable} ${folder.unreadable === 1 ? 'folder or file' : 'folders or files'} could not be read and ${folder.unreadable === 1 ? 'is' : 'are'} not shown.`,
        kind: 'error',
    } : null, folder.dismissUnreadable);
    useToast(folder.videoToolsMissing && photos.some(p => p.IsVideo) ? {
        title: 'Videos have no picture',
        detail: 'CullSnap could not set up its video tools, so videos are shown without a picture or length. It tries again at the next start.',
        kind: 'error',
    } : null, folder.dismissVideoToolsMissing);

    // Escape goes back to the grid only if the photo was opened from there.
    const cameFromGrid = useRef(false);
    const closeSettings = () => {
        if (!dialogs.isOpen('settings')) return;
        dialogs.close('settings');
        ai.refreshStatus();
        results.reload();
    };
    const openSettings = (section: SectionId = 'general') => {
        setSettingsSection(section);
        showDialog('settings');
    };
    const changeView = (view: View) => {
        closeSettings();
        cameFromGrid.current = false;
        setView(view);
    };
    const openPhoto = () => {
        if (layout.view !== 'grid' || !activePhotoPath) return;
        cameFromGrid.current = true;
        setView('cull');
    };

    const selectEntry = (entry: ShootEntry) => {
        closeSettings();
        const list = shoot.select(entry);
        if (list.length > 0 && !list.some(p => p.Path === activePhotoPath)) active.show(list[0]);
    };

    const toPanelPerson = (c: storage.FaceCluster) => ({
        id: c.id,
        label: c.label,
        count: c.photoCount,
        thumbnail: mediaURL(photos.find(p => p.Path === c.representativePath)?.ThumbnailPath || c.representativePath),
    });

    // Left out where devices can't be read.
    const openDevice = ['darwin', 'windows', 'linux'].includes(probe?.OS ?? '') ? () => addPhotos('device') : undefined;

    const toggleAIPanel = toggleInspector;
    const confirmReanalyze = () => { if (!ai.isAnalyzing) showDialog('reanalyze'); };

    // Menu bar event listeners
    useBackendEvent('menu:settings', () => openSettings());
    useBackendEvent('menu:ai-panel', toggleAIPanel);
    useBackendEvent('menu:logs', () => { void OpenLog(); });
    // Like the keys of the page, these leave what is behind a dialog alone.
    const behindNoDialog = (act: () => void) => () => {
        if (!document.querySelector('[aria-modal="true"]')) act();
    };
    useBackendEvent('menu:help', behindNoDialog(() => showDialog('help')));
    useBackendEvent('menu:about', behindNoDialog(() => showDialog('about')));
    useBackendEvent('menu:open-folder', behindNoDialog(() => { closeSettings(); void chooseFolder(); }));
    useBackendEvent('menu:grid', behindNoDialog(() => changeView('grid')));
    useBackendEvent('menu:cull', behindNoDialog(() => changeView('cull')));
    useBackendEvent('menu:sidebar', behindNoDialog(toggleSidebar));
    useBackendEvent('menu:panels', behindNoDialog(togglePanels));

    useShortcuts({
        toggleAIPanel,
        togglePick: pickTargets,
        rate: rateTargets,
        clearRating: unrateTargets,
        move: direction => {
            const next = active.step(displayPhotos, direction, gridColumns);
            if (next) selection.select(next.Path);
            else selection.collapse();
        },
        extend: direction => {
            const next = active.step(displayPhotos, direction, gridColumns);
            if (next) selection.extend(next.Path, shown);
        },
        selectAll: () => selection.selectAll(shown),
        collapseSelection: selection.collapse,
        resizeCells: stepCell,
        togglePanels,
        showGrid: () => changeView('grid'),
        showCull: () => changeView('cull'),
        open: openPhoto,
        back: () => {
            if (several) selection.collapse();
            else if (cameFromGrid.current) changeView('grid');
        },
    });

    // Update state in place instead of reloading the folder: a reload drops the trim
    // points of files that failed, so a retry would export the untrimmed video.
    const handleExportComplete = ({ exported, contents, stopped }: model.ExportResult) => {
        if (exported.length > 0) marks.markExported(exported);
        const items = `${exported.length} ${exported.length === 1 ? 'item' : 'items'}`;
        const along = alongText(contents);
        if (stopped) toast.show({ title: 'Export stopped', detail: `${items} exported.`, kind: 'info' });
        else if (exported.length > 0) toast.show({ title: `Exported ${items}`, detail: along, kind: 'success' });
    };
    const exporting = useExportSheet(handleExportComplete);
    // Photos on their way out of the folder can't be exported.
    const startExport = () => void exporting.open({
        picked: staying.filter(p => selectedPaths.has(p.Path)),
        selected: several ? staying.filter(p => targets.includes(p.Path)) : [],
        shown: displayPhotos.filter(p => !movingPaths.has(p.Path)),
    });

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
                <Button size="small" icon={<Sparkles {...actionIcon} />} busy={ai.analyzingDir === currentDir} disabled={photos.length === 0} onClick={ai.start}>
                    Analyze with AI
                </Button>
            )}
            {ai.enabled && Object.keys(results.scores).length > 0 && !ai.isAnalyzing && (
                <Button kind="quiet" size="small" onClick={confirmReanalyze}>Re-analyze from scratch</Button>
            )}
        </>
    );

    const openActivity = () => {
        setInspectorTab('activity');
        showInspector();
    };
    const summary = ai.summary;
    const jobNotes: Record<string, JobNote | undefined> = {
        analysis: {
            detail: ai.isAnalyzing ? (
                <>
                    {modelCheck !== null && <p role="status">Checking the AI model files: {modelCheck}%. This happens only when they are new or have changed.</p>}
                    {ai.description && <p>{baseName(ai.description.photoPath)}: {ai.description.explanation}</p>}
                </>
            ) : summary && (
                <>
                    <p>{summary.scored} photos analyzed, {summary.faces} faces, {summary.clusters} people.</p>
                    {summary.described > 0 && <p>{summary.described} photos described.</p>}
                    {summary.undescribed > 0 && <p>{summary.undescribed} without a description yet. Click “Analyze with AI” to continue.</p>}
                    {summary.undescribable > 0 && <p>{summary.undescribable} without a description because the AI failed on them several times.</p>}
                </>
            ),
        },
        duplicates: duplicates.waiting ? {
            detail: `${duplicates.waiting.groups} groups in ${baseName(duplicates.waiting.dir)}`,
            action: { label: 'Review', onClick: () => { if (duplicates.waiting) { closeSettings(); void openFolder(duplicates.waiting.dir); } } },
        } : undefined,
        import: imports.deviceAction && { action: imports.deviceAction },
        'cloud-download': imports.cloudAction && { action: imports.cloudAction },
        export: exporting.lastProblem ? {
            action: { label: 'Show what failed', onClick: exporting.showProblem },
        } : exporting.lastTarget ? {
            action: { label: 'Show the folder', onClick: () => showInFileManager(exporting.lastTarget) },
        } : undefined,
    };

    return (
        <div id="App" className="app-container">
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
                        moving={movingPaths.size > 0}
                        canExport={displayPhotos.length > 0}
                        onExport={startExport}
                    />
                )}
                sidebar={(
                    <SourceList
                        currentDir={currentDir}
                        onOpenDir={dir => { closeSettings(); void openFolder(dir); }}
                        onChooseFolder={() => { closeSettings(); void chooseFolder(); }}
                        onOpenCloud={() => addPhotos('cloud')}
                        onOpenDevice={openDevice}
                        entries={entries}
                        actions={actions}
                        onOpenHelp={() => showDialog('help')}
                        onOpenSettings={() => openSettings()}
                    />
                )}
                grid={!currentDir ? (
                    <Welcome
                        onOpenDir={dir => void openFolder(dir)}
                        onChooseFolder={chooseFolder}
                        onOpenDevice={openDevice}
                        onOpenCloud={() => addPhotos('cloud')}
                    />
                ) : (<>
                    <PhotoGrid
                        cellSize={layout.cell}
                        photos={displayPhotos}
                        duplicateGroups={shoot.entry === 'all' ? movedGroups : []}
                        picked={selectedPaths}
                        rejected={marks.rejected}
                        exported={marks.exported}
                        currentPath={activePhotoPath}
                        multiSelected={several ? selection.selected : undefined}
                        onPhotoClick={(photo, how) => {
                            if (how === 'range') selection.extend(photo.Path, shown);
                            else if (how === 'add') selection.toggle(photo.Path);
                            else selection.select(photo.Path);
                            active.show(photo);
                        }}
                        // The click before it has made the photo current.
                        onPhotoOpen={openPhoto}
                        emptyText={emptyText}
                        ratings={ratings}
                        onRate={(path, stars) => void marks.setRating([path], stars)}
                        onColumnsChange={setGridColumns}
                        scores={results.scores}
                        footer={several ? (
                            <SelectionBar
                                count={targets.length}
                                allPicked={targets.every(path => selectedPaths.has(path))}
                                onPick={pickTargets}
                                onRate={rateTargets}
                                onClearRating={unrateTargets}
                                onClear={selection.collapse}
                            />
                        ) : <SizeSlider size={layout.cell} onChange={setCell} />}
                    />
                    {!several && keysHint.shown && photos.length > 0 && (
                        <KeysHint onShowAll={() => showDialog('help')} onClose={keysHint.close} />
                    )}
                </>)}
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
                page={dialogs.isOpen('settings') && (
                    <SettingsView
                        key={settingsSection}
                        initialSection={settingsSection}
                        theme={themeChoice}
                        onThemeChange={setTheme}
                        cellSize={layout.cell}
                        onCellSize={setCell}
                        onOpenAbout={() => showDialog('about')}
                        onOpenWhatsNew={() => showDialog('whatsNew')}
                        setupAIOpen={dialogs.isOpen('aiOnboarding')}
                        onSetUpAI={() => showDialog('aiOnboarding')}
                        onClose={closeSettings}
                    />
                )}
                inspector={(
                    <Tabs label="Inspector" value={inspectorTab} onChange={setInspectorTab} tabs={[
                        { value: 'ai', label: 'AI', content: (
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
                        onOpenSettings={() => openSettings('ai')}
                        onReanalyze={confirmReanalyze}
                    />
                        ) },
                        // Only while it is on screen, so that what finishes unseen stays unseen.
                        { value: 'activity', label: 'Activity', content: aiPanelVisible && inspectorTab === 'activity' && <Activity notes={jobNotes} /> },
                    ]} />
                )}
            />

            <StatusLine
                onOpenActivity={openActivity}
                extras={<SystemStatus vlmStatus={ai.vlmStatus} onVLMClick={() => { setInspectorTab('ai'); showInspector(); }} />}
            >
                {photos.length} photos • {selectedPaths.size} picked
                {folder.thumbProgress?.heicCount ? (
                    <span> • {folder.thumbProgress.heicCount} HEIC via {folder.thumbProgress.heicDecoder === 'sips' ? 'the native decoder' : 'FFmpeg (slower)'}</span>
                ) : null}
            </StatusLine>

            {exporting.sheet && (
                <ExportSheet
                    sheet={exporting.sheet}
                    onChoose={exporting.choose}
                    onRename={exporting.rename}
                    onChooseDestination={() => void exporting.chooseDestination()}
                    onSwitch={exporting.setSwitch}
                    onConfirm={exporting.confirm}
                    onClose={exporting.close}
                />
            )}
            {exporting.problem && (
                <ExportFailuresModal {...exporting.problem} onRetry={exporting.retry} onClose={exporting.dismissProblem} />
            )}

            {dialogs.isOpen('reanalyze') && (
                <ReanalyzeModal
                    photoCount={photos.filter(p => !p.IsVideo).length}
                    onConfirm={forgetPeople => { dialogs.close('reanalyze'); ai.startFromScratch(forgetPeople); }}
                    onClose={() => dialogs.close('reanalyze')}
                />
            )}

            {duplicates.plan && (
                <DuplicateReviewModal
                    groups={duplicates.plan}
                    selectedPaths={selectedPaths}
                    ratings={ratings}
                    note={duplicates.notComparedNote}
                    onConfirm={() => void duplicates.confirmMove(openFolder)}
                    onCancel={duplicates.cancelPlan}
                />
            )}

            {dialogs.isOpen('about') && <AboutModal onClose={() => dialogs.close('about')} />}
            {dialogs.isOpen('help') && <HelpModal onClose={() => dialogs.close('help')} />}
            {dialogs.isOpen('addPhotos') && (
                <AddSheet
                    initialTab={addTab}
                    os={probe?.OS ?? ''}
                    importing={imports.importing}
                    downloading={imports.downloading}
                    onChooseFolder={chooseFolder}
                    onImport={imports.startImport}
                    onDownload={imports.startDownload}
                    onClose={() => dialogs.close('addPhotos')}
                />
            )}
            {imports.shownResult && (
                <CloudResultDialog
                    result={imports.shownResult}
                    onOpen={dir => { imports.closeResult(); closeSettings(); void openFolder(dir); }}
                    onClose={imports.closeResult}
                />
            )}
            <ImportsMoveModal onShowFolder={showInFileManager} onMoved={followMoves} />
            {dialogs.isOpen('whatsNew') && <WhatsNewModal onClose={() => dialogs.close('whatsNew')} />}

            <RatingFilesNotice files={ratingFiles} onOpenSettings={() => openSettings()} />
            <DeviceToast onImport={() => addPhotos('device')} />

            <AIOnboardingModal visible={dialogs.isOpen('aiOnboarding')} onClose={() => dialogs.close('aiOnboarding')} />

            <UpdateToast />
            <ToastRegion />
        </div>
    );
}

export default App;
