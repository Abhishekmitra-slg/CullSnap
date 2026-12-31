import { useState, useEffect } from 'react';
import { X } from 'lucide-react';
import { GetChangelog } from '../../wailsjs/go/app/App';

interface HelpModalProps {
    onClose: () => void;
}

const tabs = ['Getting Started', 'Shortcuts', 'Features', 'Exporting', "What's New"] as const;
type Tab = (typeof tabs)[number];

function Kbd({ children }: { children: React.ReactNode }) {
    return (
        <kbd
            style={{
                background: 'var(--bg-surface)',
                padding: '2px 8px',
                borderRadius: 4,
                border: '1px solid var(--border-color)',
                fontSize: 'var(--font-11)',
                fontFamily: 'inherit',
                fontWeight: 600,
                minWidth: 24,
                display: 'inline-block',
                textAlign: 'center',
            }}
        >
            {children}
        </kbd>
    );
}

function ShortcutRow({ keys, description }: { keys: React.ReactNode; description: string }) {
    return (
        <div style={{ display: 'flex', alignItems: 'center', gap: 12, padding: '6px 0' }}>
            <div style={{ minWidth: 100, display: 'flex', gap: 4, flexShrink: 0 }}>{keys}</div>
            <span style={{ color: 'var(--text-secondary)', fontSize: 'var(--font-13)' }}>{description}</span>
        </div>
    );
}

function GettingStartedTab() {
    const steps = [
        {
            title: '1. Open a folder',
            text: 'Click Open Folder, or Add photos in the sidebar, to load your photos, RAW files, and videos. Folders you opened before stay under Sources.',
        },
        {
            title: '2. Browse & review',
            text: 'Use arrow keys or click thumbnails to navigate. The Info tab beside the photo shows its details.',
        },
        {
            title: '3. Pick your keepers',
            text: 'Press S or P to pick the photos you want to keep. The sidebar lists what is picked and what is still unreviewed. Use star ratings (1\u20135) to rank quality.',
        },
        {
            title: '4. Find duplicates',
            text: 'Click Similar shots in the sidebar to automatically detect near-identical photos using perceptual hashing. A RAW file and the JPEG or HEIC with the same name count as one photo and always stay together, along with their .xmp edit files. You review the result before anything moves. Confirmed duplicates go to a "duplicates" folder, and Undo Last Move puts them back.',
        },
        {
            title: '5. Export',
            text: 'Click Export to copy your picked photos to a new folder. Video trim points are preserved during export.',
        },
    ];

    return (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <p style={{ color: 'var(--text-secondary)', fontSize: 'var(--font-13)', margin: 0, lineHeight: 1.6 }}>
                CullSnap helps you quickly sort through large photo collections. Here's the typical workflow:
            </p>
            {steps.map((step) => (
                <div key={step.title}>
                    <div style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--text-primary)', marginBottom: 4 }}>
                        {step.title}
                    </div>
                    <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                        {step.text}
                    </div>
                </div>
            ))}
        </div>
    );
}

function ShortcutsTab() {
    return (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div>
                <h4 style={{ margin: '0 0 8px', fontSize: 'var(--font-12)', color: 'var(--accent)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>
                    Navigation
                </h4>
                <ShortcutRow
                    keys={<><Kbd>&larr;</Kbd><Kbd>&uarr;</Kbd></>}
                    description="Previous photo"
                />
                <ShortcutRow
                    keys={<><Kbd>&rarr;</Kbd><Kbd>&darr;</Kbd></>}
                    description="Next photo"
                />
            </div>
            <div>
                <h4 style={{ margin: '0 0 8px', fontSize: 'var(--font-12)', color: 'var(--accent)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>
                    Window
                </h4>
                <ShortcutRow keys={<><Kbd>Shift</Kbd><Kbd>Ctrl/⌘</Kbd></>} description="Click to select a range, or to add one photo (then P and the stars apply to all)" />
                <ShortcutRow keys={<><Kbd>Ctrl/⌘</Kbd><Kbd>A</Kbd></>} description="Select every photo shown (Ctrl/⌘ D or Esc goes back to one)" />
                <ShortcutRow keys={<><Kbd>Ctrl/⌘</Kbd><Kbd>+</Kbd><Kbd>−</Kbd></>} description="Larger or smaller photos in the grid" />
                <ShortcutRow keys={<><Kbd>G</Kbd><Kbd>E</Kbd></>} description="Grid view, or Cull view with one large photo" />
                <ShortcutRow keys={<Kbd>Enter</Kbd>} description="In the grid, look at the photo large (Esc goes back)" />
                <ShortcutRow keys={<><Kbd>Ctrl/⌘</Kbd><Kbd>B</Kbd></>} description="Show or hide the sidebar" />
                <ShortcutRow keys={<><Kbd>I</Kbd><Kbd>A</Kbd></>} description="Show or hide the inspector" />
                <ShortcutRow keys={<Kbd>H</Kbd>} description="Hide both side panels, or bring them back" />
            </div>
            <div>
                <h4 style={{ margin: '0 0 8px', fontSize: 'var(--font-12)', color: 'var(--accent)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>
                    Zoom
                </h4>
                <ShortcutRow
                    keys={<Kbd>Z</Kbd>}
                    description="Switch between fit and 100% (or click the photo)"
                />
                <ShortcutRow
                    keys={<><Kbd>Shift</Kbd><Kbd>&larr;&uarr;&darr;&rarr;</Kbd></>}
                    description="Move around a zoomed photo (or drag it)"
                />
                <ShortcutRow
                    keys={<Kbd>F</Kbd>}
                    description="Zoom to the next detected face"
                />
                <ShortcutRow
                    keys={<Kbd>Esc</Kbd>}
                    description="Back to fit"
                />
            </div>
            <div>
                <h4 style={{ margin: '0 0 8px', fontSize: 'var(--font-12)', color: 'var(--accent)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>
                    Picks & Ratings
                </h4>
                <ShortcutRow
                    keys={<><Kbd>S</Kbd><Kbd>P</Kbd></>}
                    description="Pick or unpick the current photo"
                />
                <ShortcutRow keys={<Kbd>X</Kbd>} description="Reject. Rejected in the filters offers to move the rejects aside" />
                <ShortcutRow keys={<Kbd>U</Kbd>} description="Take pick and reject away" />
                <ShortcutRow keys={<><Kbd>Shift</Kbd><Kbd>P</Kbd><Kbd>X</Kbd><Kbd>1–5</Kbd></>} description="Mark, and move on to the next photo" />
                <ShortcutRow keys={<><Kbd>Shift</Kbd><Kbd>P</Kbd><Kbd>X</Kbd><Kbd>1–5</Kbd></>} description="Mark, and move on to the next photo" />
                <ShortcutRow
                    keys={<><Kbd>1</Kbd> <span style={{ color: 'var(--text-muted)', fontSize: 'var(--font-11)' }}>to</span> <Kbd>5</Kbd></>}
                    description="Set star rating (press again to clear)"
                />
                <ShortcutRow keys={<Kbd>0</Kbd>} description="Clear the star rating" />
            </div>
        </div>
    );
}

function FeaturesTab() {
    const features = [
        {
            title: 'Smart Deduplication',
            text: 'Uses perceptual hashing (dHash) to find visually similar photos, even if they differ in resolution or compression. Photos are scored by quality to help you pick the best version.',
        },
        {
            title: 'Star Ratings',
            text: 'Rate photos from 1 to 5 stars using keyboard shortcuts or by clicking stars on thumbnails. Ratings persist across sessions. They are also saved in .xmp files beside the photos, which Lightroom reads for RAW photos (it ignores them for JPEG and HEIC). Stars changed in another program are picked up when you open the folder or come back to the window. If both changed, CullSnap asks which to keep. Ratings from an earlier version are saved beside the photos only when you choose to. You can switch this off in Settings.',
        },
        {
            title: 'RAW Image Support',
            text: 'Native Pure Go support for 11 camera RAW formats: CR2, CR3, ARW, NEF, DNG, RAF, RW2, ORF, NRW, PEF, SRW. All formats are handled natively with zero external dependencies. RAW files show format badges in the grid and viewer. A RAW and the JPEG or HEIC of the same name are shown as one photo, marked RAW+JPEG, and a pick or a star goes to both. You can switch this off in the Type filter or in Settings.',
        },
        {
            title: 'Video Support',
            text: 'Browse and preview video files alongside photos. Set trim points in the viewer to export only the portion you need. Requires FFmpeg.',
        },
        {
            title: 'Themes',
            text: 'Choose Dark, Light or Follow system in Settings, under Appearance. CullSnap remembers the choice.',
        },
        {
            title: 'System Metrics',
            text: 'Settings, under Diagnostics, shows real-time CPU, memory, disk and network usage while it is open.',
        },
        {
            title: 'HEIC/HEIF Support',
            text: 'Native support for iPhone HEIC/HEIF photos. On macOS, uses the built-in sips decoder for fast hardware-accelerated conversion. Falls back to FFmpeg on Windows and Linux. You can switch between decoders in Settings > HEIC Decoder.',
        },
        {
            title: 'Cloud Albums',
            text: "Browse and cull photos from Google Drive and iCloud without manual downloads. Choose Add photos, then Cloud albums, to connect your cloud storage. Photos are mirrored locally for fast culling, and your selections persist across sessions.",
        },
        {
            title: 'Import from Device (macOS)',
            text: "Connect an iPhone or iPad via USB and CullSnap will detect it automatically. Choose Add photos, then Device, or use the auto-detect notification to import photos for culling. Photos are saved to \"CullSnap Imports\" in your Pictures folder, or a folder you choose in Settings, and CullSnap never deletes them.",
        },
    ];

    return (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            {features.map((f) => (
                <div key={f.title}>
                    <div style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--text-primary)', marginBottom: 4 }}>
                        {f.title}
                    </div>
                    <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                        {f.text}
                    </div>
                </div>
            ))}
        </div>
    );
}

function ExportingTab() {
    return (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <p style={{ color: 'var(--text-secondary)', fontSize: 'var(--font-13)', margin: 0, lineHeight: 1.6 }}>
                Export copies your picked photos, RAW files, and videos to a new folder, keeping originals untouched. Each photo brings its .xmp edit files and, for a Live Photo, its video. A RAW and its JPEG or HEIC shown as one photo are picked together: the JPEG or HEIC is exported, and the RAW too if you switch that on in the export. With the two shown separately, pick each file you want. An export leaves the picks as they are and marks the photos as exported.
            </p>

            <div>
                <div style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--text-primary)', marginBottom: 4 }}>
                    How to export
                </div>
                <ol style={{ margin: 0, paddingLeft: 20, fontSize: 'var(--font-12)', color: 'var(--text-secondary)', lineHeight: 1.8 }}>
                    <li>Pick the photos you want to keep (press <strong>S</strong> or click checkmarks)</li>
                    <li>Click the <strong>Export</strong> button in the sidebar</li>
                    <li>Choose a destination folder</li>
                    <li>Name your export session (a default timestamp name is provided)</li>
                </ol>
            </div>

            <div>
                <div style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--text-primary)', marginBottom: 4 }}>
                    Video trimming
                </div>
                <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                    If you set trim points on a video in the viewer, the exported file will contain only the trimmed segment. This requires FFmpeg to be installed on your system.
                </div>
            </div>

            <div>
                <div style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--text-primary)', marginBottom: 4 }}>
                    Supported formats
                </div>
                <div style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                    Images: JPG, JPEG, PNG, HEIC, HEIF, CR2, CR3, ARW, NEF, DNG, RAF, RW2, ORF, NRW, PEF, SRW. Videos: MP4, MOV, AVI, MKV, WEBM (when FFmpeg is available).
                </div>
            </div>
        </div>
    );
}

function WhatsNewTab() {
    const [changelog, setChangelog] = useState('');
    useEffect(() => {
        GetChangelog().then(setChangelog).catch(console.error);
    }, []);
    if (!changelog) {
        return <p style={{ color: 'var(--text-secondary)', fontSize: 'var(--font-12)' }}>Loading changelog...</p>;
    }
    const blocks = changelog.split(/\n(?=## \[v)/);
    return (
        <div style={{ fontSize: 'var(--font-12)', lineHeight: 1.6 }}>
            {blocks.map((block, i) => {
                const lines = block.split('\n');
                const headerLine = lines.find(l => l.startsWith('## ['));
                if (!headerLine) return null;
                const match = headerLine.match(/## \[(.+?)\] - (.+)/);
                if (!match) return null;
                const version = match[1];
                const date = match[2];
                const content = lines
                    .filter(l => !l.startsWith('## [') && !l.startsWith('# ') && !l.startsWith('<!--') && l.trim() !== '')
                    .join('\n');
                return (
                    <details key={version} open={i === 0} style={{ marginBottom: 8 }}>
                        <summary style={{ cursor: 'pointer', fontWeight: 600, padding: '4px 0' }}>
                            {version} <span style={{ fontWeight: 400, color: 'var(--text-secondary)' }}>({date})</span>
                        </summary>
                        <div style={{ paddingLeft: 12, color: 'var(--text-secondary)' }}>
                            {content.split('\n').map((line, j) => {
                                if (line.startsWith('### ')) {
                                    return <h4 key={j} style={{ fontSize: 'var(--font-12)', fontWeight: 600, margin: '8px 0 4px', color: 'var(--text-primary)' }}>{line.slice(4)}</h4>;
                                }
                                if (line.startsWith('- ')) {
                                    const text = line.slice(2).replace(/\*\(([^)]+)\)\*\s*/, '[$1] ');
                                    return <div key={j} style={{ paddingLeft: 8, marginBottom: 2 }}>• {text}</div>;
                                }
                                return null;
                            })}
                        </div>
                    </details>
                );
            })}
        </div>
    );
}

export function HelpModal({ onClose }: HelpModalProps) {
    const [activeTab, setActiveTab] = useState<Tab>('Getting Started');

    return (
        <div className="settings-overlay" onClick={onClose}>
            <div className="settings-modal glass-panel" role="dialog" aria-modal="true" aria-label="Help" onClick={e => e.stopPropagation()} style={{ maxWidth: 540 }}>
                <div className="settings-header">
                    <h2>Help</h2>
                    <button className="btn icon-btn" onClick={onClose}><X size={16} /></button>
                </div>

                {/* Tab bar */}
                <div
                    style={{
                        display: 'flex',
                        gap: 2,
                        borderBottom: '1px solid var(--border-color)',
                        paddingBottom: 0,
                        marginBottom: 4,
                    }}
                >
                    {tabs.map((tab) => (
                        <button
                            key={tab}
                            onClick={() => setActiveTab(tab)}
                            style={{
                                background: 'none',
                                border: 'none',
                                borderBottom: activeTab === tab ? '2px solid var(--accent)' : '2px solid transparent',
                                padding: '8px 14px',
                                fontSize: 'var(--font-12)',
                                fontWeight: activeTab === tab ? 600 : 400,
                                color: activeTab === tab ? 'var(--text-primary)' : 'var(--text-secondary)',
                                cursor: 'pointer',
                                transition: 'color 0.15s, border-color 0.15s',
                            }}
                        >
                            {tab}
                        </button>
                    ))}
                </div>

                {/* Tab content */}
                <section className="settings-section" style={{ flex: 1, overflowY: 'auto' }}>
                    {activeTab === 'Getting Started' && <GettingStartedTab />}
                    {activeTab === 'Shortcuts' && <ShortcutsTab />}
                    {activeTab === 'Features' && <FeaturesTab />}
                    {activeTab === 'Exporting' && <ExportingTab />}
                    {activeTab === "What's New" && <WhatsNewTab />}
                </section>
            </div>
        </div>
    );
}
