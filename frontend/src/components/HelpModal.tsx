import { useState, useEffect, type ReactNode } from 'react';
import { GetChangelog } from '../../wailsjs/go/app/App';
import { KeyTable } from '../command-box/KeyTable';
import { keyRows } from '../commands';
import { Dialog } from '../ui/Dialog/Dialog';
import { Tabs } from '../ui/Tabs/Tabs';
import styles from './HelpModal.module.css';

const tabs = ['Getting Started', 'Shortcuts', 'Features', 'Exporting', "What's New"] as const;
/** What Help can be opened at. */
export type HelpTopic = (typeof tabs)[number];

interface HelpModalProps {
    /** The topic it opens with, such as the key list for a button named after it. */
    initialTab?: HelpTopic;
    onClose: () => void;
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
            text: 'Click Similar shots in the sidebar to automatically detect near-identical photos using perceptual hashing. A RAW file and the JPEG or HEIC with the same name count as one photo and always stay together, along with their .xmp edit files. The groups then open one after the other side by side, with the photo the search would keep marked Suggested and why: N goes to the next, K keeps a photo or not, and nothing moves until you confirm "Move similar shots". Moved photos go to a "duplicates" folder, and Undo Last Move puts them back.',
        },
        {
            title: '5. Export',
            text: 'Click Export to copy your picked photos to a new folder. Video trim points are preserved during export.',
        },
    ];

    return (
        <div className={styles.stack}>
            <p className={styles.intro}>
                CullSnap helps you quickly sort through large photo collections. Here's the typical workflow:
            </p>
            {steps.map((step) => (
                <div key={step.title}>
                    <div className={styles.heading}>
                        {step.title}
                    </div>
                    <div className={styles.text}>
                        {step.text}
                    </div>
                </div>
            ))}
        </div>
    );
}

function ShortcutsTab() {
    const rows = keyRows();
    return (
        <>
            <KeyTable groups={(['Photo', 'Go', 'View', 'Shoot', 'App'] as const)
                .map(group => ({ group, rows: rows.filter(r => r.group === group) }))} />
            <p>With the mouse, Shift and a click select a range, and Ctrl or Command and a click add one photo. A mark then goes to all of them.</p>
            <p>Undo takes back marks and moves of this folder. It does not reach exports, imports, settings, AI results or merged people.</p>
        </>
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
            title: 'Eye check',
            text: 'The AI analysis says when a face may have its eyes closed, or that it is unsure, in the inspector. It is an opinion: laughing and looking down can read as closed eyes, and how many closed eyes it misses on real photos has not been measured. It never changes a score or a ranking.',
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
            text: "Connect an iPhone or iPad via USB and CullSnap will detect it automatically. Choose Add photos, then Device, or use the auto-detect notification to import photos for culling. On a Mac, you copy the photos of an iPhone or camera with Image Capture; the Device tab shows how. Imported photos are saved to \"CullSnap Imports\" in your Pictures folder, or a folder you choose in Settings, and CullSnap never deletes them.",
        },
    ];

    return (
        <div className={styles.list}>
            {features.map((f) => (
                <div key={f.title}>
                    <div className={styles.heading}>
                        {f.title}
                    </div>
                    <div className={styles.text}>
                        {f.text}
                    </div>
                </div>
            ))}
        </div>
    );
}

function ExportingTab() {
    return (
        <div className={styles.stack}>
            <p className={styles.intro}>
                Export copies your picked photos, RAW files, and videos to a new folder, keeping originals untouched. Each photo brings its .xmp edit files and, for a Live Photo, its video. A RAW and its JPEG or HEIC shown as one photo are picked together: the JPEG or HEIC is exported, and the RAW too if you switch that on in the export. A switch puts the date taken before each exported name, the same for all files of a photo. With the two shown separately, pick each file you want. An export leaves the picks as they are and marks the photos as exported.
            </p>

            <div>
                <div className={styles.heading}>
                    How to export
                </div>
                <ol className={styles.steps}>
                    <li>Pick the photos you want to keep (press <strong>S</strong> or click checkmarks)</li>
                    <li>Click the <strong>Export</strong> button in the toolbar</li>
                    <li>Choose a destination folder</li>
                    <li>Name your export session (a default timestamp name is provided)</li>
                </ol>
            </div>

            <div>
                <div className={styles.heading}>
                    Video trimming
                </div>
                <div className={styles.text}>
                    If you set trim points on a video in the viewer, the exported file will contain only the trimmed segment. This requires FFmpeg to be installed on your system.
                </div>
            </div>

            <div>
                <div className={styles.heading}>
                    Supported formats
                </div>
                <div className={styles.text}>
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
        return <p className={styles.loading}>Loading changelog...</p>;
    }
    const blocks = changelog.split(/\n(?=## \[v)/);
    return (
        <div className={styles.log}>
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
                    <details key={version} open={i === 0} className={styles.release}>
                        <summary className={styles.version}>
                            {version} <span className={styles.date}>({date})</span>
                        </summary>
                        <div className={styles.changes}>
                            {content.split('\n').map((line, j) => {
                                if (line.startsWith('### ')) {
                                    return <h4 key={j} className={styles.kind}>{line.slice(4)}</h4>;
                                }
                                if (line.startsWith('- ')) {
                                    const text = line.slice(2).replace(/\*\(([^)]+)\)\*\s*/, '[$1] ');
                                    return <div key={j} className={styles.change}>• {text}</div>;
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

export function HelpModal({ initialTab = 'Getting Started', onClose }: HelpModalProps) {
    const [activeTab, setActiveTab] = useState<HelpTopic>(initialTab);
    const content: Record<HelpTopic, ReactNode> = {
        'Getting Started': <GettingStartedTab />,
        'Shortcuts': <ShortcutsTab />,
        'Features': <FeaturesTab />,
        'Exporting': <ExportingTab />,
        "What's New": <WhatsNewTab />,
    };

    return (
        <Dialog title="Help" onClose={onClose}>
            <div className={styles.help}>
                <Tabs
                    label="Help topics"
                    value={activeTab}
                    onChange={next => setActiveTab(next as HelpTopic)}
                    tabs={tabs.map(tab => ({
                        value: tab, label: tab,
                        // Only the shown topic is built, so the change log is read only when it is asked for.
                        content: tab === activeTab && <div className={styles.topic}>{content[tab]}</div>,
                    }))}
                />
            </div>
        </Dialog>
    );
}
