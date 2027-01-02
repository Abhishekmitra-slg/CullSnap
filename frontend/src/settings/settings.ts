import type {AppConfig} from '../backend';

export type SectionId = 'general' | 'appearance' | 'import' | 'export' | 'ai' | 'aiAnalysis' | 'aiProviders' | 'aiAssistants' | 'aiPrograms' | 'aiUse' | 'storage' | 'diagnostics';

/** The sections, each with the page of the guide that F1 opens there. */
export const SECTIONS: { id: SectionId; title: string; guide: string; parent?: SectionId }[] = [
    { id: 'general', title: 'General', guide: 'settings' },
    { id: 'appearance', title: 'Appearance', guide: 'window' },
    { id: 'import', title: 'Import', guide: 'devices' },
    { id: 'export', title: 'Export', guide: 'export' },
    { id: 'ai', title: 'AI', guide: 'ai' },
    { id: 'aiAnalysis', title: 'AI analysis', guide: 'ai', parent: 'ai' },
    { id: 'aiProviders', title: 'AI providers', guide: 'providers', parent: 'ai' },
    { id: 'aiAssistants', title: 'Assistants', guide: 'providers', parent: 'ai' },
    { id: 'aiPrograms', title: 'Connected programs', guide: 'connected-programs', parent: 'ai' },
    { id: 'aiUse', title: 'Use and cost', guide: 'usage', parent: 'ai' },
    { id: 'storage', title: 'Storage', guide: 'storage' },
    { id: 'diagnostics', title: 'Diagnostics', guide: 'problems' },
];

/** A name of AppConfig, the settings that the backend keeps. */
export type ConfigKey = Exclude<keyof AppConfig, 'convertValues'>;

/** One setting as the view lists it. Its control is in controls.tsx, under the same id. */
export interface Setting {
    id: string;
    section: SectionId;
    title: string;
    help?: string;
    /** Words that find it besides those of its title and help. */
    words?: string;
    /** The value of AppConfig that it changes. */
    key?: ConfigKey;
    /** Only on a Mac. */
    macOnly?: boolean;
    /** Has no effect while AI scoring is off. */
    needsAI?: boolean;
    /** Holds a table, which takes the width of the view. */
    wide?: boolean;
}

export const SETTINGS = [
    { id: 'ratingsInXMP', section: 'general', key: 'ratingsInXMP', title: 'Save star ratings beside the photos',
        help: 'Saved in .xmp files. Lightroom reads them for RAW photos. It ignores them for JPEG and HEIC, where darktable and digiKam can use them. CullSnap never changes the photos themselves.',
        words: 'xmp lightroom stars sidecar' },
    { id: 'autoUpdate', section: 'general', key: 'autoUpdate', title: 'Updates',
        help: 'Off: no checks and no network calls. Notify only: tells you when a new version is there. Auto-update: downloads and installs it. Changes take effect after a restart.',
        words: 'version upgrade automatic' },
    { id: 'advance', section: 'general', title: 'Advance after marking',
        help: 'A pick, reject or star moves on to the next photo, unless several are selected. With Shift a key does so anyway.', words: 'auto next pick cull' },
    { id: 'about', section: 'general', title: 'About CullSnap', words: 'version license contributors' },
    { id: 'whatsNew', section: 'general', title: 'What’s new', words: 'changelog release notes' },
    { id: 'logs', section: 'general', title: 'Logs', help: 'The record of what CullSnap did, for a report of a problem.', words: 'log file debug' },

    { id: 'theme', section: 'appearance', title: 'Theme', words: 'dark light system colours' },
    { id: 'pairs', section: 'appearance', title: 'Show RAW and JPEG as one photo',
        help: 'A RAW file and the JPEG or HEIC of the same name are one photo in the grid. Marks go to both.', words: 'pair heic grid' },
    { id: 'strip', section: 'appearance', title: 'Filmstrip instead of the grid',
        help: 'In view Cull the photos are in one row below the large one.', words: 'strip row cull' },
    { id: 'canvas', section: 'appearance', title: 'Background behind the photo', words: 'canvas black white grey brightness' },
    { id: 'photoSize', section: 'appearance', title: 'Photo size in the grid', words: 'cell thumbnail bigger smaller zoom' },

    { id: 'importsDir', section: 'import', key: 'importsDir', title: 'Imports folder',
        help: 'New imports go here. Photos you already imported stay where they are.', words: 'phone camera device' },

    { id: 'exportSidecars', section: 'export', key: 'exportSidecars', title: 'Export .xmp files', words: 'ratings sidecar' },
    { id: 'exportLiveVideo', section: 'export', key: 'exportLiveVideo', title: 'Export the video of a Live Photo', words: 'movie mov iphone' },
    { id: 'exportRAW', section: 'export', key: 'exportRAW', title: 'Export the RAW file of a picked JPEG or HEIC', words: 'raw pair' },
    { id: 'exportDatePrefix', section: 'export', key: 'exportDatePrefix', title: 'Put the date taken before exported names', words: 'rename file name' },

    { id: 'aiOverview', section: 'ai', title: 'Overview' },
    { id: 'aiScoringEnabled', section: 'aiAnalysis', key: 'aiScoringEnabled', title: 'AI analysis',
        help: 'Scores photos, finds faces and describes photos. With CullSnap’s models everything stays on this computer. Small copies are sent to an AI provider only if you add one and confirm a run.', words: 'artificial intelligence analyze scoring' },
    { id: 'aiDescribeWith', section: 'aiAnalysis', title: 'Describe photos with', words: 'provider api key openai gemini openrouter cloud model budget' },
    { id: 'aiModels', section: 'aiAnalysis', title: 'Face and sharpness models', help: 'About 270 MB, downloaded once.', words: 'onnx download', needsAI: true },
    { id: 'aiEngine', section: 'aiAnalysis', title: 'Description model', words: 'vlm model gemma engine start stop', needsAI: true },
    { id: 'keepAIEngineRunning', section: 'aiAnalysis', key: 'keepAIEngineRunning', title: 'Keep the description model loaded',
        help: 'Starts the next analysis faster, but holds gigabytes of memory while idle.', words: 'memory idle engine running', needsAI: true },
    { id: 'aiWeights', section: 'aiAnalysis', title: 'Score weights',
        help: 'Weights are brought to 100% in total. The score only counts what was measured.', words: 'aesthetic sharpness face composition', needsAI: true },
    { id: 'aiInstructions', section: 'aiAnalysis', title: 'Your instructions',
        help: 'Added to CullSnap’s own instructions for every photo, on this computer and with a provider.', words: 'prompt custom', needsAI: true },
    { id: 'aiData', section: 'aiAnalysis', title: 'AI descriptions and model', help: 'Delete all descriptions and rankings, or the model that makes them. Scores, faces and people stay.', words: 'clear delete remove' },

    { id: 'aiProviders', section: 'aiProviders', title: 'Your providers',
        help: 'Companies and programs that AI analysis can send small copies of photos to. A company bills you for your own key, and CullSnap counts that against the budget you set. A program on this computer is counted as free.',
        words: 'api key openai gemini openrouter anthropic mistral groq ollama lm studio budget agreement withdraw' },

    // Shown, with its page, only where the backend has assistants, see SettingsView.
    { id: 'assistants', section: 'aiAssistants', title: 'Assistants',
        help: 'Ask about your photos and get suggested marks. Nothing is marked, moved or exported unless you say so.',
        words: 'codex gemini claude chat' },

    // Shown only where the backend lets programs connect.
    { id: 'connectedPrograms', section: 'aiPrograms', title: 'Your programs',
        words: 'script terminal command line cullsnap automate claude codex cursor connect' },

    { id: 'aiTokens', section: 'aiUse', title: 'This month', words: 'tokens usage cost money budget', wide: true },
    { id: 'aiRecord', section: 'aiUse', title: 'Record of AI use',
        help: 'What was done to which photo, and by what. Save it as a CSV file, which holds names of folders, files and people, or clear it to delete it.',
        words: 'export csv history audit who did what clear delete remove' },

    { id: 'maxCloudCacheMB', section: 'storage', key: 'maxCloudCacheMB', title: 'Cloud cache limit', words: 'google drive icloud size gb' },
    { id: 'cloudAlbums', section: 'storage', title: 'Cached cloud albums', words: 'google drive icloud clear' },
    { id: 'cacheSizes', section: 'storage', title: 'Thumbnails and prepared pictures', words: 'cache disk space size' },
    { id: 'aiStorage', section: 'storage', title: 'AI files', words: 'model runtime disk space size' },

    { id: 'useNativeSips', section: 'diagnostics', key: 'useNativeSips', title: 'Use native macOS HEIC decoder',
        help: 'Uses sips. FFmpeg, the other way, is 3 to 5 times slower.', words: 'heic decoder ffmpeg iphone', macOnly: true },
    { id: 'maxConnections', section: 'diagnostics', key: 'maxConnections', title: 'Max connections', help: 'Requests the media server answers at once.', words: 'performance' },
    { id: 'thumbnailWorkers', section: 'diagnostics', key: 'thumbnailWorkers', title: 'Thumbnail workers', help: 'Thumbnails made at once.', words: 'performance speed' },
    { id: 'scannerWorkers', section: 'diagnostics', key: 'scannerWorkers', title: 'Scanner workers', help: 'Video lengths read at once.', words: 'performance speed' },
    { id: 'systemInfo', section: 'diagnostics', title: 'System', words: 'os cpu ram ffmpeg memory storage' },
    { id: 'metrics', section: 'diagnostics', title: 'Load right now', words: 'cpu disk network metrics performance' },
    { id: 'reset', section: 'diagnostics', title: 'Reset to defaults', words: 'restore factory' },
] as const satisfies readonly Setting[];

export type SettingId = (typeof SETTINGS)[number]['id'];

/** Values of AppConfig that are not offered, and why. */
export const NOT_OFFERED: Partial<Record<ConfigKey, string>> = {
    serverIdleTimeoutSec: 'an internal limit',
    cacheDir: 'follows the data folder',
    aiProvider: 'changed by its own call',
    probe: 'measured, shown under System',
};

/** The settings that the words of a search all occur in. */
export function search(settings: readonly Setting[], query: string): Setting[] {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    const sectionTitle = (id: SectionId) => SECTIONS.find(section => section.id === id)?.title ?? '';
    return settings.filter(setting => {
        const text = [setting.title, setting.help, setting.words, sectionTitle(setting.section)].join(' ').toLowerCase();
        return words.every(word => text.includes(word));
    });
}
