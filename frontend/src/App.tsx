import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState, useLayoutEffect } from 'react';
import { FilterBar } from './filters/FilterBar';
import { applyFilters, filterNames, inRun, NO_FILTERS, passes, sortPhotos, type FlagFilter } from './filters/filtering';
import { PhotoGrid } from './grid/PhotoGrid';
import { SizeSlider } from './grid/SizeSlider';
import { Viewer } from './loupe/Viewer';
import { ActionBar } from './loupe/ActionBar';
import { CANVAS_CHOICES } from './loupe/canvas';
import { Filmstrip } from './loupe/Filmstrip';
import { Menu } from './ui/Menu/Menu';
import type { ClickKind } from './grid/PhotoGrid';
import actionBarStyles from './loupe/ActionBar.module.css';
import { SettingsView } from './settings/SettingsView';
import { RunSheetHost } from './cloudai/RunSheet';
import { SETTINGS, type SectionId } from './settings/settings';
import { AddSheet, type AddRequest, type AddTab } from './add/AddSheet';
import { CloudResultDialog } from './add/CloudResultDialog';
import { useImports } from './add/useImports';
import { CommandBox } from './command-box/CommandBox';
import { ShortcutSheet } from './command-box/ShortcutSheet';
import { COMMANDS } from './commands';
import { AnalysisCounts } from './components/AnalysisCounts';
import { AboutModal } from './components/AboutModal';
import { Guide } from './guide/Guide';
import { pageInFront } from './guide/inFront';
import { ReanalyzeModal } from './components/ReanalyzeModal';
import { ImportsMoveModal } from './components/ImportsMoveModal';
import { DuplicateReviewModal } from './components/DuplicateReviewModal';
import { UpdateToast } from './components/UpdateToast';
import { WhatsNewModal } from './components/WhatsNewModal';
import { AIOnboardingModal } from './components/AIOnboardingModal';
import { InfoTab } from './inspector/InfoTab';
import { FacesTab } from './people/FacesTab';
import { PeopleView, type PeopleAsk } from './people/PeopleView';
import type { FaceRequest } from './loupe/Viewer';
import { DeviceToast } from './components/DeviceToast';
import { toast } from './ui/Toast/toast';
import { ToastRegion } from './ui/Toast/ToastRegion';
import { useToast } from './ui/Toast/useToast';
import { RatingFilesNotice } from './components/RatingFilesNotice';
import { SelectionBar } from './components/SelectionBar';
import { ExportFailuresModal } from './components/ExportFailuresModal';
import { SystemStatus } from './components/SystemStatus';
import type {ExportResult, FaceCluster, Photo} from './backend';
import { alongText } from './export/alongText';
import { useAIResults } from './hooks/useAIResults';
import { useAIRun } from './hooks/useAIRun';
import { useBackendEvent } from './hooks/useBackendEvent';
import { AssistantTab } from './assistant/AssistantTab';
import type { RequestEvent } from './assistant/types';
import { reviewPaidAnalysis } from './cloudai/runRequest';
import { listenToAssistant } from './assistant/assistantStore';
import { useAssistants } from './settings/useAssistants';
import { useReview } from './review/useReview';
import { cellOf } from './review/rows';
import { ReviewFoot, ReviewHead, WaitingBar } from './review/ReviewBar';
import { Reason } from './review/Reason';
import { useDialogs } from './hooks/useDialogs';
import { useHistory } from './hooks/useHistory';
import { useEditMenu } from './hooks/useEditMenu';
import { AcknowledgeAgentRequest, OpenLog } from '../wailsjs/go/app/App';
import { ExportSheet } from './export/ExportSheet';
import { useExportSheet } from './export/useExportSheet';
import { usePairs } from './hooks/usePairs';
import { useStacks } from './hooks/useStacks';
import { Compare } from './compare/Compare';
import { compareWith, planMoves, reviewGroups } from './compare/rules';
import { useRejects } from './hooks/useRejects';
import { useStartAtTop, useUntouched } from './hooks/useStartAtTop';
import { RejectsDialog } from './components/RejectsDialog';
import { filesOf, shownAs } from './shots';
import { useModelCheck } from './hooks/useModelCheck';
import { usePhotoFilters } from './hooks/usePhotoFilters';
import { useMarkMakers } from './hooks/useMarkMakers';
import { useRatingFiles } from './hooks/useRatingFiles';
import { useShoot } from './hooks/useShoot';
import { useScoreOrder } from './hooks/useScoreOrder';
import { useShootEntry } from './hooks/useShootEntry';
import { useSelection } from './hooks/useSelection';
import { useShortcuts, type ShortcutActions } from './hooks/useShortcuts';
import { useStartup } from './hooks/useStartup';
import { useTheme } from './hooks/useTheme';
import { mediaURL } from './mediaURL';
import { formatCount } from './numbers';
import { baseName } from './paths';
import type { ShootEntry } from './shootEntries';
import type { View } from './shell/layout';
import { Activity, type JobNote } from './shell/Activity';
import { useProgramRequests } from './connect/requestsStore';
import { visible } from './assistant/parseMarkdown';
import { Shell } from './shell/Shell';
import { SourceList } from './shell/SourceList';
import { StatusLine } from './shell/StatusLine';
import { MarkingNow } from './assistant/MarkingNow';
import { UsageStatus } from './usage/UsageStatus';
import { Toolbar } from './shell/Toolbar';
import { useLayout } from './shell/useLayout';
import { Button } from './ui/Button/Button';
import { KeysHint } from './welcome/KeysHint';
import { newChoice } from './hooks/latestChoice';
import { useFolderDrop } from './welcome/useFolderDrop';
import { useKeysHint } from './welcome/useKeysHint';
import { Welcome } from './welcome/Welcome';
import { Tabs } from './ui/Tabs/Tabs';
import { Ban, FolderOpen, Layers, Sparkles, Undo2 } from 'lucide-react';

const NO_SIZES: ReadonlyMap<string, { width: number; height: number }> = new Map();

function App() {
    const { choice: themeChoice, setChoice: setTheme } = useTheme();
    const [gridColumns, setGridColumns] = useState(1);
    const { layout, setView, setOrder, setCell, stepCell, resize, toggleSidebar, toggleInspector, showInspector, togglePanels, setPairs, setAdvance, setStrip, setCanvas } = useLayout();
    const aiPanelVisible = !layout.hidden.inspector;
    const dialogs = useDialogs();
    const { show: showDialog } = dialogs;
    const [guide, setGuide] = useState<{ page?: string; over: boolean } | null>(null);
    // Without a page, the one for what is on the screen. An open guide stays as it is.
    const openGuide = (page = pageInFront()) =>
        setGuide(open => open ?? { page, over: !!document.querySelector('[aria-modal="true"]') });
    const { probe } = useStartup(useCallback(() => showDialog('whatsNew'), [showDialog]));

    const { folder, marks, active, duplicates, dates, openFolder, chooseFolder, followMoves, showInFileManager, trim } = useShoot();
    const { dir: currentDir, photos } = folder;
    const { picked: selectedPaths, ratings } = marks;
    const { path: activePhotoPath } = active;
    const ratingFiles = useRatingFiles(folder.photosDir, marks.reloadRatings);
    useFolderDrop(dir => void openFolder(dir));
    const keysHint = useKeysHint();
    const imports = useImports(dir => { closePage(); void openFolder(dir); });
    const [faceRequest, setFaceRequest] = useState<FaceRequest | null>(null);
    const [addRequest, setAddRequest] = useState<AddRequest>({ tab: 'folder' });
    // Adding from elsewhere is a choice too: a folder still being looked for must not open over it.
    const addPhotos = (tab: AddTab, askedBy?: string) => { newChoice(); setAddRequest({ tab, askedBy }); showDialog('addPhotos'); };

    const photoFilters = usePhotoFilters(folder.photosDir);
    const { filters } = photoFilters;
    const results = useAIResults(currentDir, activePhotoPath, photoFilters.keepPeople);
    const ai = useAIRun(currentDir, results.clear);
    const modelCheck = useModelCheck();
    const [settingsSection, setSettingsSection] = useState<SectionId>('general');
    const [settingsQuery, setSettingsQuery] = useState('');
    const [settingsAsked, setSettingsAsked] = useState(0);
    const [inspectorTab, setInspectorTab] = useState('info');
    const { order } = layout;
    // While this folder is analyzed, the order by score is the one from when it was
    // chosen. The order by stars holds, too: a star must not move the photo it is on.
    const orderScores = useScoreOrder(
        currentDir, results.loadedDir, results.scores, ai.analyzingDir === currentDir && order === 'score');
    const pairs = usePairs(layout.pairs, photos, marks);
    const { raws, one } = pairs;
    const { picked: pickedPhotos, rejected: rejectedPhotos, exported: exportedPhotos, ratings: photoRatings } = pairs.marks;
    const orderRatings = useScoreOrder(folder.photosDir, marks.loadedDir, photoRatings, order === 'stars');
    const rejects = useRejects({
        dir: folder.photosDir,
        remove: gone => {
            folder.update(list => list.filter(p => !gone.has(p.Path)));
            duplicates.reread(); // a photo that was to stay may be among them
        },
        reload: openFolder,
    }, pairs.halfRejected, marks.history);
    // Photos on their way out of the folder, or back into it, can't be marked or exported.
    const movingPaths = useMemo(
        () => new Set([...duplicates.movingPaths, ...rejects.movingPaths]), [duplicates.movingPaths, rejects.movingPaths]);
    const staying = useMemo(() => one(photos.filter(p => !movingPaths.has(p.Path))), [photos, movingPaths, one]);
    const shootMarks = { picked: pickedPhotos, rejected: rejectedPhotos, ratings: photoRatings, exported: exportedPhotos };
    const setFlagFilter = (flag: FlagFilter) => photoFilters.set({ flag });
    const shoot = useShootEntry(staying, shootMarks, filters.flag, setFlagFilter);
    const makers = useMarkMakers(folder.photosDir, marks);
    const facts = useMemo(() => ({
        picked: pickedPhotos, rejected: rejectedPhotos, exported: exportedPhotos, ratings: photoRatings,
        scores: results.scores, people: results.people, withRAW: raws, makers,
    }), [pickedPhotos, rejectedPhotos, exportedPhotos, photoRatings, results.scores, results.people, raws, makers]);

    // The current photo stays when a mark makes it fail the filters, but not when
    // the filters change. Set during the render, so that it is never missing for one frame.
    const [held, setHeld] = useState({ filters, path: '', belonged: false });
    if (held.filters !== filters || held.path !== activePhotoPath) {
        const current = staying.find(p => p.Path === activePhotoPath);
        setHeld({ filters, path: activePhotoPath, belonged: current !== undefined && passes(current, filters, facts) });
    }
    const keep = held.belonged && held.filters === filters ? held.path : '';
    const filtered = useMemo(() => applyFilters(staying, filters, facts, keep), [staying, filters, facts, keep]);
    // A face asked for is forgotten when its photo is left before it was shown.
    if (faceRequest && (layout.view !== 'cull' || faceRequest.path !== activePhotoPath)) setFaceRequest(null);
    const faceShown = useCallback(() => setFaceRequest(null), []);
    const takenAt = dates.dir === folder.photosDir ? dates.takenAt : null;
    const ordered = useMemo(
        () => sortPhotos(filtered.shown, order, { ratings: orderRatings, scores: orderScores, takenAt }),
        [filtered.shown, order, orderRatings, orderScores, takenAt]);
    const stacks = useStacks(folder.photosDir, ordered, staying, duplicates.similar);
    const displayPhotos = stacks.photos;

    // No key may mark a photo that can't be seen. Whatever takes the current photo
    // off the screen (a filter, another entry, a move, the folder being read again),
    // the next one that was after it takes its place.
    const showActive = active.show;
    const before = useRef<string[]>([]);
    const untouched = useUntouched(folder.photosDir);
    useLayoutEffect(() => {
        const paths = displayPhotos.map(p => p.Path);
        const last = before.current;
        before.current = paths;
        if (paths.includes(activePhotoPath)) return;
        // A closed stack that hides it opens instead, as after an undo, a click on a
        // face, or when the groups arrive late. Not while the folder is untouched:
        // the photo is then nobody's choice, and the one on screen takes its place.
        const stack = stacks.hidden.get(activePhotoPath);
        if (stack !== undefined && !untouched.current) {
            stacks.setOpen(stack, true);
            return;
        }
        const at = last.indexOf(activePhotoPath);
        const left = new Set(paths);
        // A file that is now part of a pair goes to the photo that stands for it.
        const partner = [...raws].find(([, raw]) => raw === activePhotoPath)?.[0];
        const next = partner && left.has(partner) ? partner : at < 0 ? paths[0]
            : last.slice(at + 1).find(path => left.has(path)) ?? last.slice(0, at).reverse().find(path => left.has(path)) ?? paths[0];
        if (next === undefined && !activePhotoPath) return;
        showActive(displayPhotos.find(p => p.Path === next) ?? null);
    });
    useStartAtTop(untouched, displayPhotos[0], activePhotoPath, showActive);
    // From the start on, not from when the tab opens: nothing said meanwhile is lost.
    useEffect(() => listenToAssistant(), []);
    // Read again as the settings open and close, where assistants are added.
    const assistants = useAssistants(dialogs.isOpen('settings'))?.filter(one => one.setUp) ?? [];

    // Every other filter is cleared, so that none of them hides a photo of the run.
    // A lasting function: a review asks for it after waiting.
    const showRun = useRef<(paths: string[]) => boolean>(() => false);
    const showRunPhotos = useCallback((paths: string[]) => showRun.current(paths), []);
    const { set: setFilters } = photoFilters;
    const clearRunFilter = useCallback(() => setFilters({ run: NO_FILTERS.run }), [setFilters]);
    const undoRef = useRef(() => {});
    const visibleFiles = useMemo(() => new Set(filesOf(displayPhotos.map(p => p.Path), raws)), [displayPhotos, raws]);
    const suggestions = useReview({
        dir: folder.photosDir, marks, raws, showPhotos: showRunPhotos, visible: visibleFiles,
        filterRun: filters.run, clearRunFilter, undo: useCallback(() => undoRef.current(), []),
    });
    const { review, rowsAt, byFile } = suggestions;
    // A review opens the stacks, so that none of its photos is hidden in one.
    const openStacks = useEffectEvent(() => stacks.openAll());
    useEffect(() => {
        if (review) openStacks();
    }, [review, displayPhotos.length]);
    const cellSuggestions = useMemo(() => {
        if (byFile.size === 0) return undefined;
        const marked = displayPhotos.flatMap(p => {
            const cell = cellOf(rowsAt(p.Path), review?.run ?? null);
            return cell ? [[p.Path, cell] as const] : [];
        });
        return new Map(marked);
    }, [byFile, rowsAt, displayPhotos, review]);

    const shown = displayPhotos.map(p => p.Path);
    const selection = useSelection(activePhotoPath, shown);
    // What the next mark applies to.
    const targets = selection.targets.filter(path => !movingPaths.has(path));
    const strip = layout.view === 'cull' && layout.strip;
    const toggleStack = (path: string) => {
        const cell = stacks.cells.get(path);
        if (!cell) return;
        // Closing hides the others, so the photo that stays on screen becomes current.
        if (cell.open) {
            const members = displayPhotos.filter(p => stacks.cells.get(p.Path)?.id === cell.id);
            const keep = duplicates.similar.flatMap(g => g.shots).filter(s => s.keep).flatMap(s => s.paths);
            const cover = members.find(p => keep.includes(p.Path)) ?? members[0];
            if (members.some(p => p.Path === activePhotoPath) && cover) {
                selection.select(cover.Path);
                active.show(cover);
            }
        }
        stacks.setOpen(cell.id, !cell.open);
    };
    // In a strip up and down move by one photo, as there is one row.
    const columns = strip ? 1 : gridColumns;
    const [canvasMenu, setCanvasMenu] = useState<{ x: number; y: number; from: Element | null } | null>(null);
    // A menu without a button leaves giving the focus back to its caller.
    const closeCanvasMenu = () => {
        if (canvasMenu?.from instanceof HTMLElement) canvasMenu.from.focus({ preventScroll: true });
        setCanvasMenu(null);
    };
    const clickPhoto = (photo: Photo, how: ClickKind) => {
        if (how === 'range') selection.extend(photo.Path, shown);
        else if (how === 'add') selection.toggle(photo.Path);
        else selection.select(photo.Path);
        active.show(photo);
    };
    const emptyAction = () => hiding.length > 0 ? { label: 'Clear filters', onClick: photoFilters.clear } : undefined;
    // Also a single photo that is not the current one, so that what a key marks is seen.
    const several = targets.length > 1 || (targets.length === 1 && targets[0] !== activePhotoPath);
    // A paid run can be kept to these.
    const narrowed = several ? { paths: targets, selected: true }
        : filtered.shown.length < staying.length ? { paths: filtered.shown.map(p => p.Path), selected: false } : null;
    // After a mark the next photo, if that is asked for. Never with several, which
    // would leave all but one of them behind, and not after a mark was taken away.
    const advance = (marked: boolean, asked = layout.advance) => {
        if (!asked || !marked || several) return;
        const next = active.step(displayPhotos, 'ArrowRight', columns);
        if (next) selection.select(next.Path);
    };
    const allPicked = targets.length > 0 && targets.every(path => pickedPhotos.has(path));
    const allRejected = targets.length > 0 && targets.every(path => rejectedPhotos.has(path));
    const commonStars = targets.length > 0 && targets.every(path => photoRatings[path] === photoRatings[targets[0]])
        ? photoRatings[targets[0]] ?? 0 : 0;
    // In a review a mark of the person's own settles the row.
    const settle = () => suggestions.choose(targets, 'left');
    const pickTargets = (next?: boolean) => {
        if (targets.length === 0) return;
        settle();
        pairs.togglePick(targets);
        advance(!allPicked, next);
    };
    const rateTargets = (stars: number, next?: boolean) => {
        if (targets.length === 0) return;
        settle();
        pairs.rate(targets, stars);
        advance(commonStars !== stars, next);
    };
    const unrateTargets = () => { if (targets.length > 0) pairs.setRating(targets, 0); };
    const rejectTargets = (next?: boolean) => {
        if (targets.length === 0) return;
        settle();
        pairs.reject(targets);
        advance(true, next);
    };
    const unflagTargets = () => { if (targets.length > 0) pairs.unflag(targets); };
    const chooseTargets = (state: 'accepted' | 'left') => {
        if (targets.length === 0) return;
        suggestions.choose(targets, state);
        advance(true);
    };

    // What went wrong, or what happened, and has no job of its own to show it.
    useToast(ai.problem ? { title: 'AI analysis', detail: ai.problem, kind: 'error' } : null, ai.dismissProblem);
    useToast(marks.problem ? { title: 'Not saved', detail: marks.problem, kind: 'error' } : null, marks.dismissProblem);
    useToast(duplicates.notice ? {
        title: 'Similar shots', detail: duplicates.notice, kind: duplicates.noticeIsProblem ? 'error' : 'info',
        duration: duplicates.noticeCanUndo && !duplicates.noticeIsProblem ? 10_000 : undefined,
        action: duplicates.noticeCanUndo ? { label: 'Undo', onClick: () => void duplicates.undo(openFolder) } : undefined,
    } : null, duplicates.dismissNotice);
    useToast(folder.unreadable > 0 ? {
        title: 'Some files are not shown',
        detail: `${folder.unreadable} ${folder.unreadable === 1 ? 'folder or file' : 'folders or files'} could not be read and ${folder.unreadable === 1 ? 'is' : 'are'} not shown.`,
        kind: 'error',
    } : null, folder.dismissUnreadable);
    useToast(folder.videoToolsMissing && photos.some(p => p.IsVideo) ? {
        // Videos seen before keep their picture, so this can't say that none has one.
        title: 'Video tools are missing',
        detail: 'CullSnap could not set up its video tools, so new videos get no picture or length. It tries again at the next start.',
        kind: 'error',
    } : null, folder.dismissVideoToolsMissing);

    // Escape goes back to the grid only if the photo was opened from there.
    const cameFromGrid = useRef(false);
    // The photos that Compare shows, with the folder they are of.
    // Either chosen photos, or one group after the other of the similar shots.
    const [comparing, setComparing] = useState<{ dir: string } & ({ paths: string[]; start: string } | { group: number }) | null>(null);
    const similarGroups = useMemo(() => reviewGroups(duplicates.stored, staying), [duplicates.stored, staying]);
    const inReview = comparing && 'group' in comparing && comparing.dir === folder.photosDir && similarGroups.length > 0
        ? Math.min(comparing.group, similarGroups.length - 1) : -1;
    const reviewed = inReview < 0 ? undefined : similarGroups[inReview];
    const comparePaths = reviewed?.paths ?? (comparing && 'paths' in comparing ? comparing.paths : undefined);
    const comparePhotos = useMemo(() => {
        if (!comparing || comparing.dir !== folder.photosDir || !comparePaths) return [];
        const byPath = new Map(staying.map(p => [p.Path, p]));
        return comparePaths.flatMap(path => byPath.get(path) ?? []);
    }, [comparing, comparePaths, folder.photosDir, staying]);
    const openReview = (path?: string) => {
        const group = similarGroups.findIndex(g => path !== undefined && g.paths.includes(path));
        setComparing({ dir: folder.photosDir, group: Math.max(group, 0) });
    };
    // A search that found something leads straight to its groups.
    const searched = duplicates.found && similarGroups.length > 0;
    const startReview = useEffectEvent(() => {
        duplicates.seen();
        openReview();
    });
    useEffect(() => { if (searched) startReview(); }, [searched]);
    // The backend puts picked and starred photos first, so the groups are read
    // again once a change of marks has been saved.
    const rereadGroups = useEffectEvent(() => {
        if (duplicates.stored.length > 0) duplicates.reread();
    });
    useEffect(() => {
        const timer = setTimeout(rereadGroups, 300);
        return () => clearTimeout(timer);
    }, [marks.picked, marks.rejected, marks.ratings]);
    const movePlan = planMoves(similarGroups, marks, photos);
    const compareOpen = comparePhotos.length > 0;
    // The inspector tells of the photo that has the focus in Compare.
    const [compareFocus, setCompareFocus] = useState('');
    const inspected = (compareOpen ? comparePhotos.find(p => p.Path === compareFocus) : undefined) ?? active.photo;
    const inspectedPath = inspected?.Path ?? '';
    const openCompare = () => {
        if (!folder.photosDir || dialogs.isOpen('people') || dialogs.isOpen('settings')) return;
        const chosen = new Set(several ? targets : []);
        const present = new Set(staying.map(p => p.Path));
        const group = duplicates.similar
            .map(g => g.shots.flatMap(shot => shot.paths.filter(p => present.has(p)).slice(0, 1)))
            .find(members => members.includes(activePhotoPath)) ?? [];
        const members = new Set(group);
        // In the order of the list, whatever is selected or grouped.
        const inOrder = (paths: Set<string>) => ordered.filter(p => paths.has(p.Path));
        const photos = compareWith(activePhotoPath, displayPhotos, inOrder(chosen), inOrder(members));
        if (photos.length < 2) {
            toast.show({ title: 'Nothing to compare', detail: 'Compare needs two photos.', kind: 'info' });
            return;
        }
        const paths = photos.map(p => p.Path);
        setComparing({ dir: folder.photosDir, paths, start: paths.includes(activePhotoPath) ? activePhotoPath : paths[0] });
    };
    // Goes back to where the person was, on the photo they looked at last.
    const closeCompare = (focused: string) => {
        setComparing(null);
        // One in a closed stack leads to the stack, and does not open it.
        const stack = stacks.hidden.get(focused);
        const photo = displayPhotos.find(p => stack === undefined ? p.Path === focused : stacks.cells.get(p.Path)?.id === stack)
            ?? ordered.find(p => p.Path === focused);
        if (!photo) return;
        selection.select(photo.Path);
        active.show(photo);
    };
    // Settings, People and Compare all lie over the photos.
    const closePage = () => {
        setComparing(null);
        dialogs.close('people');
        if (!dialogs.isOpen('settings')) return;
        dialogs.close('settings');
        ai.refreshStatus();
        results.reload();
    };
    const [peopleAsk, setPeopleAsk] = useState<PeopleAsk | null>(null);
    const openPeople = () => {
        setPeopleAsk(null);
        closePage();
        showDialog('people');
    };
    const openSettings = (section: SectionId = 'general', query = '') => {
        dialogs.close('people');
        setSettingsSection(section);
        setSettingsQuery(query);
        // Asking for the same setting again shows it again, whatever the search says by now.
        if (query) setSettingsAsked(n => n + 1);
        showDialog('settings');
    };
    const changeView = (view: View) => {
        closePage();
        cameFromGrid.current = false;
        setView(view);
    };
    const openPhoto = () => {
        if (layout.view !== 'grid' || !activePhotoPath) return;
        cameFromGrid.current = true;
        setView('cull');
    };

    const toPerson = (c: FaceCluster) => ({
        id: c.id,
        label: c.label,
        count: c.photoCount,
        thumbnail: mediaURL(photos.find(p => p.Path === c.representativePath)?.ThumbnailPath || c.representativePath),
    });

    const people = results.people.map(toPerson);
    const personNames = new Map([...results.people, ...results.hiddenPeople].map(c => [c.id, c.label]));
    const pictureOf = (path: string) => mediaURL(photos.find(p => p.Path === path)?.ThumbnailPath || path);
    const showPerson = (id: number) => {
        photoFilters.setPeople([id]);
        closePage();
    };
    const showPersonPhoto = (id: number, path: string) => {
        // A ranked RAW is not in the list while it is shown as part of its JPEG.
        const shownPath = shownAs(path, raws);
        const photo = photos.find(p => p.Path === shownPath);
        showPerson(id);
        if (!photo) return;
        selection.select(shownPath);
        active.show(photo);
        setView('cull');
    };

    const openDevice = ['darwin', 'windows', 'linux'].includes(probe?.OS ?? '') ? () => addPhotos('device') : undefined;

    const toggleAIPanel = toggleInspector;
    const confirmReanalyze = () => { if (!ai.isAnalyzing) showDialog('reanalyze'); };

    useBackendEvent('menu:settings', () => openSettings());
    useBackendEvent('menu:ai-panel', toggleAIPanel);
    useBackendEvent('menu:logs', () => { void OpenLog(); });
    // Like the keys of the page, these leave what is behind a dialog alone.
    const behindNoDialog = (act: () => void) => () => {
        if (!document.querySelector('[aria-modal="true"]')) act();
    };
    useBackendEvent('menu:help', () => openGuide());
    useBackendEvent('menu:about', behindNoDialog(() => showDialog('about')));
    useBackendEvent('menu:open-folder', behindNoDialog(() => { closePage(); void chooseFolder(); }));
    useBackendEvent('menu:grid', behindNoDialog(() => changeView('grid')));
    useBackendEvent('menu:cull', behindNoDialog(() => changeView('cull')));
    useBackendEvent('menu:sidebar', behindNoDialog(toggleSidebar));
    useBackendEvent('menu:panels', behindNoDialog(togglePanels));

    const inFolder = useMemo(() => new Set(photos.map(p => p.Path)), [photos]);
    // The files of a step that was just taken back or done again. The view goes to
    // them once the list with the changed marks is drawn, as a filter may have
    // hidden their photo until then.
    const sought = useRef<ReadonlySet<string> | null>(null);
    useLayoutEffect(() => {
        const wanted = sought.current;
        if (!wanted) return;
        sought.current = null;
        if (wanted.has(activePhotoPath)) return;
        const matches = (p: Photo) => wanted.has(p.Path);
        // One in a closed stack opens it by becoming current.
        const photo = displayPhotos.find(matches) ?? ordered.find(matches);
        if (photo) clickPhoto(photo, 'only'); // else the filters hide it, and they stay as they are
    });
    const similarBusy = duplicates.isRunning || duplicates.movingPaths.size > 0;
    const history = useHistory(marks, {
        count: paths => new Set(paths.map(path => shownAs(path, raws))).size,
        present: path => inFolder.has(path) && !movingPaths.has(path),
        // Brings the view to a photo of the step, unless one is current.
        show: paths => { sought.current = new Set(paths.map(path => shownAs(path, raws))); },
        moves: {
            rejects: { busy: rejects.busy, undo: rejects.undo },
            similar: { busy: similarBusy, undo: async () => duplicates.undo(openFolder) },
        },
    });

    const keyActions: ShortcutActions = {
        openCommandBox: () => showDialog('commandBox'),
        openShortcuts: () => showDialog('shortcuts'),
        openGuide: () => openGuide(),
        undo: () => void history.undo(),
        redo: () => void history.redo(),
        toggleAIPanel,
        togglePick: () => pickTargets(),
        reject: () => rejectTargets(),
        unflag: unflagTargets,
        rate: stars => rateTargets(stars),
        pickAndNext: () => pickTargets(true),
        rejectAndNext: () => rejectTargets(true),
        rateAndNext: stars => rateTargets(stars, true),
        clearRating: unrateTargets,
        move: direction => {
            const next = active.step(displayPhotos, direction, columns);
            if (next) selection.select(next.Path);
            else selection.collapse();
        },
        extend: direction => {
            const next = active.step(displayPhotos, direction, columns);
            if (next) selection.extend(next.Path, shown);
        },
        selectAll: () => {
            stacks.openAll();
            selection.selectAll(ordered.map(p => p.Path));
        },
        collapseSelection: selection.collapse,
        resizeCells: stepCell,
        togglePanels,
        compare: openCompare,
        showGrid: () => changeView('grid'),
        showCull: () => changeView('cull'),
        // Enter on a closed stack shows what is in it.
        open: () => {
            if (review) {
                chooseTargets('accepted');
                return;
            }
            const cell = stacks.cells.get(activePhotoPath);
            if (!cell || cell.open) openPhoto();
            else if (similarGroups.some(g => g.paths.includes(activePhotoPath))) openReview(activePhotoPath);
            else stacks.setOpen(cell.id, true);
        },
        back: () => {
            if (several) selection.collapse();
            else if (review) suggestions.done();
            else if (cameFromGrid.current) changeView('grid');
        },
    };
    useShortcuts(keyActions);
    useEditMenu(keyActions);

    // Update state in place instead of reloading the folder: a reload drops the trim
    // points of files that failed, so a retry would export the untrimmed video.
    const handleExportComplete = ({ exported, contents, stopped }: ExportResult) => {
        if (exported.length > 0) marks.markExported(exported);
        const items = `${exported.length} ${exported.length === 1 ? 'item' : 'items'}`;
        const along = alongText(contents);
        if (stopped) toast.show({ title: 'Export stopped', detail: `${items} exported.`, kind: 'info' });
        else if (exported.length > 0) toast.show({ title: `Exported ${items}`, detail: along, kind: 'success' });
    };
    const exporting = useExportSheet(handleExportComplete);
    // Photos on their way out of the folder can't be exported.
    const startExport = () => void exporting.open({
        picked: pairs.picks(photos.filter(p => !movingPaths.has(p.Path))),
        selected: several ? staying.filter(p => targets.includes(p.Path)) : [],
        // With those in closed stacks: they are as much part of what is shown.
        shown: ordered.filter(p => !movingPaths.has(p.Path)),
    });

    // A step that the assistant asks for opens as if the person had asked for
    // it. Nothing happens until they confirm it there.
    const reviewRequest = (request: RequestEvent, askedBy: string) => {
        switch (request.kind) {
            // These are not about the photos of one folder.
            case 'open':
                closePage();
                if (request.files?.[0]) void openFolder(request.files[0]);
                return;
            case 'import':
                addPhotos('device', askedBy);
                return;
            case 'cloud':
                addPhotos('cloud', askedBy);
                return;
            case 'setting': {
                const setting = SETTINGS.find(s => 'key' in s && s.key === request.name);
                openSettings(setting?.section, setting?.title);
                return;
            }
            case 'install':
                openSettings('aiAnalysis');
                return;
            case 'show':
                openSettings(request.name as SectionId);
                void AcknowledgeAgentRequest(request.id).catch(e => console.error('[assistant] failed to close the request:', e));
                return;
        }
        if (request.folder !== folder.photosDir) {
            toast.show({ title: `Open the folder “${baseName(request.folder)}” first`, kind: 'info' });
            return;
        }
        switch (request.kind) {
            case 'rejects':
                rejects.ask(askedBy);
                break;
            case 'similar':
                if (movePlan.plan.length > 0) {
                    duplicates.ask(movePlan.plan, askedBy);
                }
                else toast.show({ title: 'There are no similar shots to move', kind: 'info' });
                break;
            case 'export': {
                const files = new Set(request.files);
                void exporting.open({
                    picked: pairs.picks(photos.filter(p => !movingPaths.has(p.Path))),
                    selected: staying.filter(p => files.has(p.Path)),
                    shown: ordered.filter(p => !movingPaths.has(p.Path)),
                }, 'selected', askedBy);
                break;
            }
            case 'paid_analysis':
                void reviewPaidAnalysis(request.folder, request.scope ?? 'missing', askedBy);
                break;
            case 'keep':
                openReview(request.files?.[0]);
                break;
            case 'ratings':
                ratingFiles.askAgain();
                break;
            case 'name':
            case 'hide':
            case 'merge':
                openPeople();
                setPeopleAsk({ kind: request.kind, people: request.people ?? [], name: request.name, askedBy });
        }
    };

    const entry = (id: ShootEntry, label: string) =>
        ({ id, label, current: inReview < 0 && shoot.entry === id, count: shoot.count(id), onSelect: () => { closePage(); shoot.select(id); } });
    const entries = [
        entry('all', 'All'),
        entry('picked', 'Picked'),
        entry('unreviewed', 'Unreviewed'),
        entry('rejected', 'Rejected'),
        // Not a filter: it opens the groups, or searches when there is none.
        {
            id: 'similar', label: 'Similar shots', current: inReview >= 0,
            // No search has been made yet, so "0" would claim there are none.
            count: similarGroups.length > 0 || duplicates.completed ? similarGroups.length : undefined,
            onSelect: () => {
                closePage();
                if (similarGroups.length > 0) openReview();
                else if (!duplicates.isRunning && photos.length > 0) void duplicates.find();
            },
        },
    ];
    // Which filters hide the photos, if they are why nothing is shown. Picked and
    // Unreviewed on their own say it in their own words.
    const names = displayPhotos.length === 0 && staying.length > 0
        ? filterNames(filters, id => results.people.find(c => c.id === id)?.label || 'a person')
        : [];
    const hiding = names.length === 1 && names[0] === filters.flag ? [] : names;
    const emptyText = !currentDir || folder.loading ? undefined : hiding.length > 0 ? `No photos match: ${hiding.join(', ')}.` : {
        all: 'No photos in this folder',
        picked: 'No picks yet. Press P on a photo to pick it.',
        unreviewed: 'Every photo has been reviewed.',
        rejected: 'No rejects. Press X on a photo to reject it.',
    }[shoot.entry];
    const actionIcon = { size: 16, strokeWidth: 1.5 };
    // A run that was paused or stopped is not listed after a restart, so the folder
    // says itself what is left. Only once its saved results are here, and only for
    // one that was begun. Videos don't count: one without a picture gets no score.
    // Photos that were scored but not yet described are left over too.
    const stills = photos.filter(p => !p.IsVideo);
    const unscored = results.loadedDir === currentDir ? stills.filter(p => !results.scores[p.Path]).length : 0;
    const undescribed = results.loadedDir === currentDir ? photos.filter(p => results.undescribed.has(p.Path)).length : 0;
    const left = unscored > 0 && unscored < stills.length ? { count: unscored, what: 'not analyzed' }
        : { count: undescribed, what: 'not described' };
    const partly = ai.enabled && ai.analyzingDir !== currentDir && left.count > 0;
    const analyzeLabel = partly ? 'Continue analysis' : 'Analyze with AI';
    const actions = (
        <>
            {shoot.entry === 'rejected' && shoot.count('rejected') > 0 && (
                <Button size="small" icon={<Ban {...actionIcon} />} busy={rejects.busy} onClick={() => rejects.ask()}>
                    Move {formatCount(shoot.count('rejected'))} {shoot.count('rejected') === 1 ? 'reject' : 'rejects'}…
                </Button>
            )}
            {rejects.undoCount > 0 && (
                <Button kind="quiet" size="small" icon={<Undo2 {...actionIcon} />} busy={rejects.busy}
                    disabled={similarBusy} onClick={() => void rejects.undo()}>
                    Put back {formatCount(rejects.undoCount)} {rejects.undoCount === 1 ? 'file' : 'files'}
                </Button>
            )}
            {(duplicates.completed || similarGroups.length > 0) && (
                <Button kind="quiet" size="small" icon={<Layers {...actionIcon} />} busy={duplicates.isRunning} onClick={() => void duplicates.find()}>
                    Search again
                </Button>
            )}
            {duplicates.undoCount > 0 && (
                <Button kind="quiet" size="small" icon={<Undo2 {...actionIcon} />} busy={duplicates.isRunning}
                    disabled={rejects.busy} onClick={() => void duplicates.undo(openFolder)}>
                    Undo Last Move
                </Button>
            )}
            {/* Moved by an earlier version, so there is no record to undo from. */}
            {duplicates.undoCount === 0 && duplicates.movedAside && (
                <>
                    <p>{formatCount(duplicates.movedAside.count)} {duplicates.movedAside.count === 1 ? 'photo is' : 'photos are'} in the folder “duplicates”</p>
                    <Button kind="quiet" size="small" icon={<FolderOpen {...actionIcon} />}
                        onClick={() => showInFileManager(duplicates.movedAside!.path)}>
                        Show duplicates folder
                    </Button>
                </>
            )}
            {partly && <p>{formatCount(left.count)} {left.count === 1 ? 'photo' : 'photos'} {left.what}</p>}
            {/* No spinner while an analysis runs: the words say it, and the status line how far it is. */}
            {ai.enabled && (
                <Button size="small" icon={<Sparkles {...actionIcon} />} disabled={photos.length === 0}
                    aria-disabled={ai.analyzingDir === currentDir || undefined}
                    onClick={ai.analyzingDir === currentDir ? undefined : ai.start}>
                    {ai.analyzingDir === currentDir ? 'Analyzing…' : analyzeLabel}
                </Button>
            )}
            {ai.enabled && Object.keys(results.scores).length > 0 && !ai.isAnalyzing && (
                <Button kind="quiet" size="small" onClick={confirmReanalyze}>Re-analyze from scratch</Button>
            )}
        </>
    );

    // What the command box can start. Over the settings and the people view it
    // acts on no photo, as the keys there don't.
    const overPage = compareOpen || dialogs.isOpen('people') || dialogs.isOpen('settings');
    const commandRuns: Partial<Record<string, () => void>> = {
        // Moving one photo on is for keys.
        ...Object.fromEntries(COMMANDS.filter(c => c.run && c.group !== 'Go' && c.id !== 'app.commands')
            .map(c => [c.id, () => c.run!(keyActions)])),
        // In the large view there is nothing to open.
        ...(layout.view === 'grid' ? { 'go.open': openPhoto } : {}),
        'go.select.all': keyActions.selectAll,
        'go.select.one': keyActions.collapseSelection,
        'view.sidebar': toggleSidebar,
        'shoot.open': () => { closePage(); void chooseFolder(); },
        'app.settings': () => openSettings(),
    };
    const rejected = shoot.count('rejected');
    const moreCommands = [
        { id: 'people', title: 'Show people', words: 'faces', run: openPeople },
        ...(assistants.length > 0 ? [{
            id: 'assistant', title: 'Ask the assistant', words: 'chat codex gemini claude',
            run: () => { closePage(); setInspectorTab('assistant'); showInspector(); },
        }] : []),
        ...(currentDir && !overPage && displayPhotos.length > 0 ? [{ id: 'export', title: 'Export…', words: 'copy save', run: startExport }] : []),
        ...(!overPage && rejected > 0 && !rejects.busy
            ? [{ id: 'rejects', title: `Move ${formatCount(rejected)} ${rejected === 1 ? 'reject' : 'rejects'}…`, run: rejects.ask }] : []),
        ...(!overPage && photos.length > 0 && !duplicates.isRunning
            ? [{ id: 'similar', title: 'Search for similar shots', words: 'duplicates', run: () => void duplicates.find() }] : []),
        ...(!overPage && ai.enabled && photos.length > 0 && !ai.isAnalyzing
            ? [{ id: 'analyze', title: analyzeLabel, words: 'ai score', run: ai.start }] : []),
    ];
    const showFile = (path: string) => {
        const photo = displayPhotos.find(p => p.Path === path);
        if (!photo) return;
        closePage();
        selection.select(path);
        active.show(photo);
        setView('cull');
    };

    const showPhotos = (paths: string[]) => {
        const run = new Set(paths);
        if (!staying.some(photo => inRun(photo.Path, run, facts))) return false;
        // Settings, People or a comparison would cover what is shown.
        closePage();
        photoFilters.set({ ...NO_FILTERS, run: paths });
        return true;
    };
    useLayoutEffect(() => {
        showRun.current = showPhotos;
        undoRef.current = () => void history.undo();
    });
    const openActivity = () => {
        setInspectorTab('activity');
        showInspector();
    };
    // One notice for the first request of a connected program; the status line
    // and Activity show the rest without interrupting.
    const programRequests = useProgramRequests();
    const toldOfRequest = useRef(false);
    const firstRequest = programRequests[0]?.title;
    const announceRequest = useEffectEvent((title: string) => {
        toast.show({ title: visible(title), kind: 'info', action: { label: 'Show', onClick: openActivity } });
    });
    useEffect(() => {
        if (!firstRequest || toldOfRequest.current) return;
        toldOfRequest.current = true;
        announceRequest(firstRequest);
    }, [firstRequest]);
    const summary = ai.summary;
    const jobNotes: Record<string, JobNote | undefined> = {
        analysis: {
            detail: ai.isAnalyzing ? (
                <>
                    {modelCheck !== null && <p role="status">Checking the model files: {modelCheck}%. This happens only when they are new or have changed.</p>}
                    {ai.description && <p>{baseName(ai.description.photoPath)}: {ai.description.explanation}</p>}
                </>
            ) : summary && (
                <>
                    <AnalysisCounts summary={summary} />
                    {summary.undescribed > 0 && <p>{summary.undescribed} without a description yet. Click “{analyzeLabel}” to continue.</p>}
                    {summary.undescribable > 0 && <p>{summary.undescribable} without a description because the AI failed on them several times.</p>}
                </>
            ),
        },
        duplicates: duplicates.waiting ? {
            detail: `${duplicates.waiting.groups} groups in ${baseName(duplicates.waiting.dir)}`,
            action: { label: 'Review', onClick: () => { if (duplicates.waiting) { closePage(); void openFolder(duplicates.waiting.dir); } } },
        } : undefined,
        import: imports.deviceAction && { action: imports.deviceAction },
        'cloud-download': imports.cloudAction && { action: imports.cloudAction },
        export: exporting.lastProblem ? {
            action: { label: 'Show what failed', onClick: exporting.showProblem },
        } : exporting.lastTarget ? {
            action: { label: 'Show the folder', onClick: () => showInFileManager(exporting.lastTarget) },
        } : undefined,
    };

    const reviewHead = review && (
        <ReviewHead by={review.by} count={suggestions.waitingInReview} onDone={suggestions.done}
            onLeaveOut={() => chooseTargets('left')} />
    );
    // The newest that waits, unless the assistant's tab shows its card already.
    const waiting = suggestions.waiting;
    const tabShown = aiPanelVisible && inspectorTab === 'assistant' && assistants.length > 0;
    const waitingHead = !review && !tabShown && !suggestions.putOff && waiting && (
        <WaitingBar proposal={waiting} more={suggestions.open.length - 1} onLater={suggestions.later}
            onReview={() => void suggestions.start(waiting.run)} />
    );
    const reviewFoot = review && (
        <ReviewFoot accepted={suggestions.acceptedInReview}
            onApply={() => void suggestions.apply(review.run, 'accepted')}
            onDismiss={() => void suggestions.dismiss(review.run)} />
    );

    return (
        <div id="App" className="app-container">
            <Shell
                // With no folder there is one empty pane, not a grid and a viewer
                // that each say there is nothing.
                layout={currentDir ? { ...layout, strip } : { ...layout, view: 'grid' }}
                onResize={resize}
                toolbar={(
                    <Toolbar
                        name={currentDir ? baseName(currentDir) : ''}
                        count={one(photos).length}
                        onShowFolder={() => showInFileManager(currentDir)}
                        view={layout.view}
                        onView={changeView}
                        peopleShown={dialogs.isOpen('people')}
                        onPeople={openPeople}
                        sidebarShown={!layout.hidden.sidebar}
                        onToggleSidebar={toggleSidebar}
                        inspectorShown={aiPanelVisible}
                        cardsShown={aiPanelVisible && inspectorTab === 'activity'}
                        onToggleInspector={toggleInspector}
                        picked={pickedPhotos.size}
                        exporting={exporting.exporting}
                        moving={movingPaths.size > 0}
                        canExport={displayPhotos.length > 0}
                        onExport={startExport}
                        filters={currentDir && (
                            <FilterBar
                                filters={filters}
                                counts={filtered.counts}
                                onChange={photoFilters.set}
                                onClear={photoFilters.clear}
                                order={order}
                                onOrder={setOrder}
                                reading={dates.reading}
                                pairs={layout.pairs}
                                onPairs={setPairs}
                                people={results.people.map(c => ({ id: c.id, label: c.label || 'Unnamed person' }))}
                                runName={review ? 'Suggested' : undefined}
                            />
                        )}
                    />
                )}
                sidebar={(
                    <SourceList
                        currentDir={currentDir}
                        onOpenDir={dir => { closePage(); void openFolder(dir); }}
                        onChooseFolder={() => { closePage(); void chooseFolder(); }}
                        onOpenCloud={() => addPhotos('cloud')}
                        onOpenDevice={openDevice}
                        entries={entries}
                        people={people}
                        filteredPeople={filters.people}
                        // Pressed again, the person who is the only filter is let go.
                        onShowPerson={id => (filters.people.length === 1 && filters.people[0] === id
                            ? photoFilters.setPeople([]) : showPerson(id))}
                        onShowPeople={openPeople}
                        actions={actions}
                        onOpenGuide={() => openGuide()}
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
                ) : !strip && (<>
                    {reviewHead || waitingHead}
                    <PhotoGrid
                        cellSize={layout.cell}
                        photos={displayPhotos}
                        picked={pickedPhotos}
                        rejected={rejectedPhotos}
                        exported={exportedPhotos}
                        raws={raws}
                        stacks={stacks.cells}
                        onToggleStack={toggleStack}
                        currentPath={activePhotoPath}
                        multiSelected={several ? selection.selected : undefined}
                        onPhotoClick={clickPhoto}
                        // The click before it has made the photo current.
                        onPhotoOpen={openPhoto}
                        emptyText={emptyText}
                        emptyAction={emptyAction()}
                        ratings={photoRatings}
                        starNotes={pairs.starNotes}
                        onRate={(path, stars) => pairs.setRating([path], stars)}
                        onColumnsChange={setGridColumns}
                        scores={results.scores}
                        suggestions={cellSuggestions}
                        footer={review && !several ? reviewFoot : several ? (
                            <SelectionBar
                                count={targets.length}
                                allPicked={targets.every(path => pickedPhotos.has(path))}
                                onPick={() => pickTargets()}
                                onReject={() => rejectTargets()}
                                onRate={stars => rateTargets(stars)}
                                onClearRating={unrateTargets}
                                onClear={selection.collapse}
                            />
                        ) : <SizeSlider size={layout.cell} onChange={setCell} />}
                    />
                    {!several && keysHint.shown && photos.length > 0 && (
                        <KeysHint onShowAll={() => showDialog('shortcuts')} onClose={keysHint.close} />
                    )}
                </>)}
                photo={currentDir && (
                    <div
                        className={actionBarStyles.stage}
                        data-canvas={layout.canvas}
                        onContextMenu={e => {
                            // A video has a menu of its own.
                            if (!(e.target instanceof Element) || !e.target.closest('.viewer-image-container') || e.target.closest('video')) return;
                            e.preventDefault();
                            setCanvasMenu({ x: e.clientX, y: e.clientY, from: document.activeElement });
                        }}
                    >
                        {strip && (reviewHead || waitingHead)}
                        <Viewer
                            photo={active.photo}
                            photos={displayPhotos}
                            sizes={dates.dir === folder.photosDir ? dates.sizes : undefined}
                            // One message about an empty result is enough, and the grid or strip has it.
                            blank={photos.length > 0 && displayPhotos.length === 0}
                            onTrimChange={trim}
                            isSelected={pickedPhotos.has(activePhotoPath || '')}
                            faceDetections={results.faces}
                            goTo={faceRequest}
                            onWent={faceShown}
                            aiPanelVisible={aiPanelVisible}
                            onFaceClick={(clusterId) => {
                                photoFilters.setPeople([clusterId]);
                                setInspectorTab('people');
                                showInspector();
                            }}
                        />
                        {activePhotoPath && <Reason rows={rowsAt(activePhotoPath)} />}
                        {strip && review && reviewFoot}
                        {strip && (
                            <Filmstrip
                                photos={displayPhotos}
                                picked={pickedPhotos}
                                rejected={rejectedPhotos}
                                exported={exportedPhotos}
                                ratings={photoRatings}
                                starNotes={pairs.starNotes}
                                raws={raws}
                                stacks={stacks.cells}
                                onToggleStack={toggleStack}
                                scores={results.scores}
                                suggestions={cellSuggestions}
                                currentPath={activePhotoPath}
                                multiSelected={several ? selection.selected : undefined}
                                onPhotoClick={clickPhoto}
                                onRate={(path, stars) => pairs.setRating([path], stars)}
                                emptyText={emptyText}
                                emptyAction={emptyAction()}
                            />
                        )}
                        {canvasMenu && (
                            <Menu
                                label="Background behind the photo"
                                at={canvasMenu}
                                onClose={closeCanvasMenu}
                                items={CANVAS_CHOICES.map(choice => ({
                                    label: choice.label,
                                    checked: layout.canvas === choice.value,
                                    onSelect: () => { setCanvas(choice.value); closeCanvasMenu(); },
                                }))}
                            />
                        )}
                        {active.photo && (
                            <ActionBar
                                count={targets.length}
                                picked={allPicked}
                                rejected={allRejected}
                                stars={commonStars}
                                note={pairs.starNotes.get(activePhotoPath)}
                                advance={layout.advance}
                                onAdvance={setAdvance}
                                strip={layout.strip}
                                onStrip={setStrip}
                                onPick={() => pickTargets()}
                                // A button shown as pressed lets go again.
                                onReject={() => allRejected ? unflagTargets() : rejectTargets()}
                                onRate={stars => rateTargets(stars)}
                            />
                        )}
                    </div>
                )}
                page={compareOpen && comparing && !dialogs.isOpen('people') && !dialogs.isOpen('settings') ? (
                    <Compare
                        key={comparePaths?.join('\n')}
                        candidates={comparePhotos}
                        start={'start' in comparing ? comparing.start : reviewed?.paths.find(p => reviewed.kept.has(p)) ?? ''}
                        review={reviewed && {
                            position: `Group ${formatCount(inReview + 1)} of ${formatCount(similarGroups.length)}`,
                            kept: reviewed.kept,
                            suggested: reviewed.suggested,
                            moving: movePlan.plan.reduce((total, g) => total + g.move.length, 0),
                            onStep: by => setComparing({
                                dir: folder.photosDir, group: Math.max(0, Math.min(similarGroups.length - 1, inReview + by)),
                            }),
                            onKeep: path => {
                                const keep = !reviewed.kept.has(path);
                                if (!keep && (pickedPhotos.has(path) || photoRatings[path])) {
                                    toast.show({ title: 'A picked or starred photo stays', kind: 'info' });
                                    return;
                                }
                                if (!keep && reviewed.kept.size === 1) {
                                    toast.show({ title: 'One photo of a group has to stay', kind: 'info' });
                                    return;
                                }
                                void duplicates.setKeep(path, keep);
                            },
                            onMove: () => duplicates.ask(movePlan.plan),
                        }}
                        marks={pairs.marks}
                        sizes={dates.dir === folder.photosDir ? dates.sizes : NO_SIZES}
                        canvas={layout.canvas}
                        onPick={path => pairs.togglePick([path])}
                        onReject={path => pairs.reject([path])}
                        onUnflag={path => pairs.unflag([path])}
                        onRate={(path, stars) => pairs.rate([path], stars)}
                        onClearRating={path => pairs.setRating([path], 0)}
                        onWin={(winner, others) => {
                            const step = marks.asOneStep(() => {
                                void marks.setFlag(filesOf([winner], raws), 'pick');
                                void marks.setFlag(filesOf(others, raws), 'reject');
                            });
                            toast.show({
                                title: others.length === 0 ? 'Picked 1' : `Picked 1, rejected ${others.length}`,
                                kind: 'success', about: 'history',
                                // Undo takes back the newest step, so it is the win only until another mark.
                                action: step ? { label: 'Undo', onClick: () => {
                                    if (marks.history.next('undo') === step) void history.undo();
                                    else toast.show({ title: 'Not undone', detail: 'You marked photos after that. Cmd/Ctrl+Z takes back one step at a time.', about: 'history' });
                                } } : undefined,
                            });
                        }}
                        onUndo={() => void history.undo()}
                        onRedo={() => void history.redo()}
                        onFocus={setCompareFocus}
                        onClose={closeCompare}
                    />
                ) : dialogs.isOpen('people') ? (
                    <PeopleView
                        people={people}
                        hiddenPeople={results.hiddenPeople.map(toPerson)}
                        currentDir={currentDir}
                        isAnalyzing={ai.isAnalyzing}
                        scores={results.scores}
                        filtered={filters.people}
                        onShow={showPerson}
                        onShowPhoto={showPersonPhoto}
                        pictureOf={pictureOf}
                        onPeopleChanged={results.reload}
                        asked={peopleAsk}
                        onClose={closePage}
                    />
                ) : dialogs.isOpen('settings') && (
                    <SettingsView
                        key={`${settingsSection} ${settingsAsked}`}
                        initialSection={settingsSection}
                        initialQuery={settingsQuery}
                        theme={themeChoice}
                        onThemeChange={setTheme}
                        pairs={layout.pairs}
                        onPairs={setPairs}
                        advance={layout.advance}
                        onAdvance={setAdvance}
                        strip={layout.strip}
                        onStrip={setStrip}
                        canvas={layout.canvas}
                        onCanvas={setCanvas}
                        cellSize={layout.cell}
                        onCellSize={setCell}
                        onOpenAbout={() => showDialog('about')}
                        onOpenWhatsNew={() => showDialog('whatsNew')}
                        setupAIOpen={dialogs.isOpen('aiOnboarding')}
                        onSetUpAI={() => showDialog('aiOnboarding')}
                        photoPath={activePhotoPath || ''}
                        onClose={closePage}
                        onAIChanged={ai.refreshStatus}
                    />
                )}
                inspector={(
                    <Tabs label="Inspector" value={inspectorTab === 'assistant' && assistants.length === 0 ? 'info' : inspectorTab} onChange={setInspectorTab} tabs={[
                        { value: 'info', label: 'Info', content: (
                            <InfoTab
                                path={inspectedPath}
                                isRAW={!!inspected?.isRAW}
                                isVideo={!!inspected?.IsVideo}
                                open={aiPanelVisible && inspectorTab === 'info'}
                                revision={[results.scores[inspectedPath]?.score, ratings[inspectedPath], ai.analyzingDir].join('|')}
                                aiEnabled={ai.enabled}
                                onReanalyze={confirmReanalyze}
                                onOpenAISettings={() => openSettings('aiAnalysis')}
                            />
                        ) },
                        { value: 'people', label: 'People', content: (
                            <FacesTab
                                path={inspectedPath}
                                isRAW={!!inspected?.isRAW}
                                isVideo={!!inspected?.IsVideo}
                                open={aiPanelVisible && inspectorTab === 'people'}
                                // Merging gives faces another person.
                                revision={[results.scores[inspectedPath]?.score, ai.analyzingDir, results.people.map(c => c.id)].join('|')}
                                analyzed={!!results.scores[inspectedPath]}
                                names={personNames}
                                onShowFace={face => {
                                    if (compareOpen) closeCompare(inspectedPath);
                                    if (layout.view !== 'cull') setView('cull');
                                    setFaceRequest({ path: inspectedPath, x: face.x, y: face.y });
                                }}
                                onShowPeople={openPeople}
                            />
                        ) },
                        // Only once one has been added: until then the only trace is in the settings.
                        ...(assistants.length > 0 ? [{ value: 'assistant', label: 'Assistant', content: (
                            <AssistantTab
                                onChangeLimit={() => openSettings('aiAssistants')}
                                assistants={assistants}
                                folder={folder.photosDir}
                                current={inspectedPath}
                                selected={() => [...selection.selected]}
                                photos={photos}
                                onPickPhoto={selection.select}
                                onReviewRequest={reviewRequest}
                                onLeave={() => { if (document.activeElement instanceof HTMLElement) document.activeElement.blur(); }}
                                waiting={suggestions.open}
                                reviewing={review?.run}
                                suggestions={{
                                    onReview: run => void suggestions.start(run),
                                    onApplyAll: run => void suggestions.apply(run, 'fits'),
                                    onDismiss: run => void suggestions.dismiss(run),
                                    onUndo: suggestions.undoRun,
                                    onShow: suggestions.showApplied,
                                    onTakeBack: run => void suggestions.takeBack(run),
                                    onShowFiles: files => void showRunPhotos([...files]),
                                }}
                            />
                        ) }] : []),
                        // Only while it is on screen, so that what finishes unseen stays unseen.
                        { value: 'activity', label: 'Activity', dot: programRequests.length > 0 && inspectorTab !== 'activity', content: aiPanelVisible && inspectorTab === 'activity' && <Activity notes={jobNotes} folder={folder.photosDir} onShowPhotos={showRunPhotos} onReview={request => reviewRequest(request, visible(request.from ?? ''))} /> },
                    ]} />
                )}
            />

            <StatusLine
                onOpenActivity={openActivity}
                extras={<>
                    <MarkingNow assistants={assistants} />
                    <SystemStatus vlmStatus={ai.vlmStatus} onVLMClick={() => openSettings('aiAnalysis')} />
                    <UsageStatus aiEnabled={ai.enabled} onOpenSettings={() => openSettings('aiUse')} />
                </>}
            >
                {one(photos).length} photos • {pickedPhotos.size} picked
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

            {rejects.asked && (
                <RejectsDialog
                    askedBy={rejects.asked.askedBy}
                    plan={rejects.asked.plan}
                    partners={rejects.asked.partners}
                    loading={rejects.planning}
                    onPartners={rejects.setPartners}
                    onConfirm={rejects.confirm}
                    onClose={rejects.cancel}
                />
            )}

            {duplicates.plan && (
                <DuplicateReviewModal
                    askedBy={duplicates.askedBy}
                    groups={duplicates.plan}
                    rejected={movePlan.rejected}
                    selectedPaths={selectedPaths}
                    ratings={ratings}
                    note={duplicates.notComparedNote}
                    onConfirm={() => { setComparing(null); void duplicates.confirmMove(openFolder); }}
                    onCancel={duplicates.cancelPlan}
                />
            )}

            {dialogs.isOpen('commandBox') && (
                <CommandBox
                    has={{
                        folder: !!currentDir && !overPage,
                        photo: targets.length > 0 && !overPage,
                        undo: !overPage && !!marks.history.next('undo'),
                        redo: !overPage && !!marks.history.next('redo'),
                    }}
                    run={commandRuns}
                    more={moreCommands}
                    people={results.people.map(c => ({ id: c.id, label: c.label || 'Unnamed person' }))}
                    onPerson={showPerson}
                    files={currentDir ? displayPhotos.map(p => ({ path: p.Path, name: baseName(p.Path) })) : []}
                    mac={probe?.OS === 'darwin'}
                    onFile={showFile}
                    onSetting={openSettings}
                    onFolder={dir => { closePage(); void openFolder(dir); }}
                    onGuide={openGuide}
                    onClose={() => dialogs.close('commandBox')}
                />
            )}
            {dialogs.isOpen('shortcuts') && <ShortcutSheet onClose={() => dialogs.close('shortcuts')} />}

            {dialogs.isOpen('about') && <AboutModal onClose={() => dialogs.close('about')} />}
            {dialogs.isOpen('addPhotos') && (
                <AddSheet
                    asked={addRequest}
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
                    onOpen={dir => { imports.closeResult(); closePage(); void openFolder(dir); }}
                    onRetry={() => imports.retry(imports.shownResult!)}
                    onClose={imports.closeResult}
                />
            )}
            <RunSheetHost photoPath={activePhotoPath || ''} narrowed={narrowed} onOpenSettings={openSettings} />
            <ImportsMoveModal onShowFolder={showInFileManager} onMoved={followMoves} />
            {dialogs.isOpen('whatsNew') && <WhatsNewModal onClose={() => dialogs.close('whatsNew')} />}

            {/* After every dialog that it can be opened over. */}
            {guide && (
                <Guide
                    page={guide.page}
                    os={probe?.OS ?? ''}
                    onSetting={guide.over ? undefined : (section, title) => { setGuide(null); openSettings(section, title); }}
                    onCommands={guide.over ? undefined : () => { setGuide(null); showDialog('commandBox'); }}
                    onShortcuts={guide.over ? undefined : () => { setGuide(null); showDialog('shortcuts'); }}
                    onClose={() => setGuide(null)}
                />
            )}

            <RatingFilesNotice files={ratingFiles} onOpenSettings={() => openSettings()} />
            <DeviceToast onImport={() => addPhotos('device')} />

            <AIOnboardingModal visible={dialogs.isOpen('aiOnboarding')} onClose={() => dialogs.close('aiOnboarding')} />

            <UpdateToast />
            <ToastRegion />
        </div>
    );
}

export default App;
