import { useState, useEffect } from 'react';
import { FolderOpen, Download, HelpCircle, FileText, Clock, Layers, Sun, Moon, Settings, Info, Cloud, Smartphone, Sparkles, Undo2, Check } from 'lucide-react';
import { model } from '../../wailsjs/go/models';
import { ExportFailuresModal } from './ExportFailuresModal';
import { baseName } from '../paths';
import { GetRecentFolders, SelectExportDirectory, ExportPhotos, OpenLog } from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';

interface SidebarProps {
    currentDir: string;
    photosCount: number;
    selectedCount: number;
    onOpenFolder: () => void;
    onLoadDir: (dir: string) => void;
    onDeduplicate: () => void;
    duplicateUndoCount: number;
    onUndoDuplicateMove: () => void;
    isDeduplicating: boolean;
    photos: model.Photo[];
    selectedPaths: Set<string>;
    onExportComplete: (exportedPaths: string[]) => void;
    theme: string;
    onThemeChange: (theme: string) => void;
    dedupCompleted: boolean;
    duplicateCount: number;
    onOpenSettings: () => void;
    onOpenAbout: () => void;
    onOpenHelp: () => void;
    onOpenCloud: () => void;
    onOpenDeviceImport?: () => void;
    probe?: { OS: string };
    aiEnabled?: boolean;
    isAnalyzing?: boolean;
    onAnalyze?: () => void;
    aiPanelVisible?: boolean;
    onToggleAIPanel?: () => void;
    hasAIScores?: boolean;
    onReanalyze?: () => void;
}

export function Sidebar({
    currentDir,
    photosCount,
    selectedCount,
    onOpenFolder,
    onLoadDir,
    onDeduplicate,
    duplicateUndoCount,
    onUndoDuplicateMove,
    isDeduplicating,
    photos,
    selectedPaths,
    onExportComplete,
    theme,
    onThemeChange,
    dedupCompleted,
    duplicateCount,
    onOpenSettings,
    onOpenAbout,
    onOpenHelp,
    onOpenCloud,
    onOpenDeviceImport,
    probe,
    aiEnabled,
    isAnalyzing,
    onAnalyze,
    aiPanelVisible,
    onToggleAIPanel,
    hasAIScores,
    onReanalyze,
}: SidebarProps) {
    const [recents, setRecents] = useState<string[]>([]);
    const [isExporting, setIsExporting] = useState(false);
    const [exportDialog, setExportDialog] = useState<{ destDir: string; folderName: string } | null>(null);
    const [exportProblem, setExportProblem] = useState<{ exportedCount: number; failures: model.ExportFailure[]; fatalError?: string } | null>(null);

    useEffect(() => {
        loadRecents();
    }, [currentDir]);

    // Imports of earlier versions get a new place during startup or "Move now".
    useBackendEvent('app-ready', () => { void loadRecents(); });
    useBackendEvent('imports-moved', () => { void loadRecents(); });

    const loadRecents = async () => {
        try {
            const folders = await GetRecentFolders();
            setRecents(folders || []);
        } catch (e) {
            console.error(e);
        }
    };

    const handleExport = async () => {
        if (selectedCount === 0) return;
        try {
            const destDir = await SelectExportDirectory();
            if (!destDir) return;
            const now = new Date();
            // toISOString() is UTC, so shift it to get the local date and time.
            const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000);
            const defaultName = "Session_" + local.toISOString().replace(/[-:T]/g, '').slice(0, 14);
            setExportDialog({ destDir, folderName: defaultName });
        } catch (e) {
            console.error(e);
        }
    };

    const handleExportConfirm = async () => {
        if (!exportDialog) return;
        const { destDir, folderName } = exportDialog;
        setExportDialog(null);
        setIsExporting(true);
        try {
            const selectedPhotos = photos.filter(p => selectedPaths.has(p.Path));
            const { exported, failures } = await ExportPhotos(selectedPhotos, destDir, folderName);
            onExportComplete(exported);
            if (failures.length > 0) setExportProblem({ exportedCount: exported.length, failures });
        } catch (e) {
            console.error(e);
            setExportProblem({ exportedCount: 0, failures: [], fatalError: String(e) });
        } finally {
            setIsExporting(false);
        }
    };

    const folderName = currentDir ? baseName(currentDir) : '';

    return (
        <div className="sidebar">
            {/* Logo + Theme toggle row */}
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16 }}>
                <div className="sidebar-logo">CullSnap</div>
                <button
                    className="btn"
                    onClick={() => onThemeChange(theme === 'dark' ? 'light' : 'dark')}
                    style={{ padding: '4px 8px', border: 'none', background: 'transparent' }}
                    title={`Switch to ${theme === 'dark' ? 'light' : 'dark'} mode`}
                >
                    {theme === 'dark' ? <Sun size={14} color="var(--text-secondary)" /> : <Moon size={14} color="var(--text-secondary)" />}
                </button>
            </div>

            {/* Action Buttons */}
            <div className="sidebar-group">
                {/* The main action until a folder is open. From then on it is Export. */}
                <button className={`btn w-full ${currentDir ? '' : 'btn-gradient'}`} onClick={onOpenFolder}>
                    <FolderOpen size={16} />
                    Open Folder
                </button>

                <button className="btn w-full mt-2" onClick={onOpenCloud}>
                    <Cloud size={16} />
                    Cloud Albums
                </button>

                {(probe?.OS === 'darwin' || probe?.OS === 'windows' || probe?.OS === 'linux') && onOpenDeviceImport && (
                    <button className="btn w-full mt-2" onClick={onOpenDeviceImport}>
                        <Smartphone size={16} />
                        Import from Device
                    </button>
                )}

                <button
                    className="btn w-full mt-2"
                    onClick={onDeduplicate}
                    disabled={isDeduplicating || photosCount === 0 || !currentDir}
                    title={dedupCompleted ? 'Re-run deduplication on this folder' : 'Find and group duplicate photos'}
                >
                    <Layers size={16} />
                    {isDeduplicating ? 'Processing...' : dedupCompleted ? 'Re-run Duplicates' : 'Find Duplicates'}
                </button>

                {dedupCompleted && duplicateCount > 0 && (
                    <div style={{ fontSize: 'var(--font-11)', color: 'var(--text-muted)', padding: '2px 4px', textAlign: 'center' }}>
                        <Check size={14} strokeWidth={1.5} aria-hidden="true" style={{ display: 'inline', verticalAlign: 'middle', marginRight: 4 }} />
                        {duplicateCount} duplicate{duplicateCount !== 1 ? 's' : ''} found
                    </div>
                )}

                {duplicateUndoCount > 0 && (
                    <button
                        className="btn w-full mt-2"
                        onClick={onUndoDuplicateMove}
                        disabled={isDeduplicating || !currentDir}
                        title={`Put ${duplicateUndoCount} moved file${duplicateUndoCount !== 1 ? 's' : ''} back in the original folder`}
                    >
                        <Undo2 size={16} />
                        Undo Last Move
                    </button>
                )}

                {aiEnabled && (
                    <>
                        <button
                            className="btn w-full mt-2"
                            onClick={onAnalyze}
                            disabled={isAnalyzing || photosCount === 0 || !currentDir}
                            title="Run AI face detection and quality scoring"
                        >
                            <Sparkles size={16} />
                            {isAnalyzing ? 'Analyzing...' : 'Analyze with AI'}
                        </button>
                        {hasAIScores && !isAnalyzing && (
                            <div style={{ textAlign: 'center', marginTop: 2 }}>
                                <button
                                    onClick={onReanalyze}
                                    disabled={!currentDir}
                                    style={{
                                        background: 'none',
                                        border: 'none',
                                        color: 'var(--text-muted)',
                                        fontSize: 'var(--font-11)',
                                        cursor: 'pointer',
                                        textDecoration: 'underline',
                                        padding: '2px 4px',
                                    }}
                                    title="Clear existing AI data and re-run analysis from scratch"
                                >
                                    Re-analyze from scratch
                                </button>
                            </div>
                        )}
                    </>
                )}
            </div>

            {/* Current folder indicator */}
            {currentDir && (
                <div style={{ padding: '4px 12px', margin: '4px 0' }}>
                    <div
                        className="text-small truncate-path"
                        title={`Click to open: ${currentDir}`}
                        style={{ color: 'var(--accent)', fontSize: 'var(--font-11)', cursor: 'pointer' }}
                        onClick={async () => {
                            try {
                                const { OpenFolderInFinder } = await import('../../wailsjs/go/app/App');
                                OpenFolderInFinder(currentDir);
                            } catch (e) {
                                console.error('Failed to open folder:', e);
                            }
                        }}
                    >
                        <FolderOpen size={14} strokeWidth={1.5} aria-hidden="true" style={{ display: 'inline', verticalAlign: 'middle', marginInlineEnd: 4 }} />
                        {folderName}
                    </div>
                </div>
            )}

            {/* Recent Folders */}
            <div className="recents-panel">
                <div className="sidebar-label" style={{ padding: '0 0 6px 0' }}>
                    <Clock size={11} style={{ display: 'inline', verticalAlign: 'middle', marginRight: 4 }} />
                    Recent
                </div>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 1, overflowY: 'auto', flex: 1 }}>
                    {recents.map((dir, i) => (
                        <button
                            key={i}
                            className="recent-item"
                            onClick={() => onLoadDir(dir)}
                            title={dir}
                        >
                            <span className="truncate-path">{baseName(dir)}</span>
                        </button>
                    ))}
                    {recents.length === 0 && (
                        <span className="text-small" style={{ padding: '4px 8px', color: 'var(--text-muted)', fontSize: 'var(--font-11)' }}>
                            No recent folders
                        </span>
                    )}
                </div>
            </div>

            {/* Bottom actions */}
            <div className="mt-auto flex flex-col gap-2">
                <button
                    className="btn btn-gradient w-full justify-center"
                    disabled={selectedCount === 0 || isExporting}
                    onClick={handleExport}
                >
                    <Download size={16} />
                    {isExporting ? 'Exporting...' : `Export (${selectedCount})`}
                </button>

                <div className="sidebar-icon-row">
                    <button className="btn w-full justify-center" onClick={OpenLog} title="Open Logs">
                        <FileText size={14} />
                    </button>
                    <button className="btn w-full justify-center" onClick={onOpenHelp} title="Help">
                        <HelpCircle size={14} />
                    </button>
                    <button className="btn w-full justify-center" onClick={onOpenAbout} title="About">
                        <Info size={14} />
                    </button>
                    <button
                        className="btn w-full justify-center"
                        onClick={onToggleAIPanel}
                        title="Toggle AI Panel (⌘I)"
                        style={{ color: aiPanelVisible ? 'var(--color-ai)' : undefined }}
                    >
                        <Sparkles size={14} />
                    </button>
                </div>
                <button
                    className="btn w-full"
                    onClick={onOpenSettings}
                    title="Settings (⌘,)"
                    style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 6, marginTop: 6, fontSize: 'var(--font-12)' }}
                >
                    <Settings size={14} />
                    Settings
                </button>
            </div>

            {/* Export Name Dialog */}
            {exportDialog && (
                <div className="export-name-dialog" onClick={() => setExportDialog(null)}>
                    <div className="export-name-dialog-box" onClick={e => e.stopPropagation()} role="dialog" aria-modal="true" aria-label="Name export folder">
                        <h3>Name Export Folder</h3>
                        <input
                            type="text"
                            value={exportDialog.folderName}
                            onChange={e => setExportDialog({ ...exportDialog, folderName: e.target.value })}
                            onKeyDown={e => { if (e.key === 'Enter') handleExportConfirm(); if (e.key === 'Escape') setExportDialog(null); }}
                            autoFocus
                        />
                        <div className="export-name-dialog-actions">
                            <button className="btn" onClick={() => setExportDialog(null)}>Cancel</button>
                            <button className="btn btn-gradient" onClick={handleExportConfirm} disabled={!exportDialog.folderName.trim()}>
                                Export
                            </button>
                        </div>
                    </div>
                </div>
            )}

            {exportProblem && <ExportFailuresModal {...exportProblem} onClose={() => setExportProblem(null)} />}
        </div>
    );
}
