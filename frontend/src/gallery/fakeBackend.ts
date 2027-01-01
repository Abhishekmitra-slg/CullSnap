// A stand-in for the Go backend and the Wails runtime. The generated bindings run
// unchanged against it. A call without a prepared answer fails, so that a screen
// which starts calling something new can't be pictured half empty by mistake.
import type * as backend from '../../wailsjs/go/app/App';
import type {app, model} from '../../wailsjs/go/models';

type Backend = typeof backend;
// Only the fields the screens read are filled in, so the results are not typed.
type Answers = {[name in keyof Backend]?: (...args: Parameters<Backend[name]>) => unknown};

const folder = '/Shoots/Harbour at dusk';

const photos = Array.from({length: 60}, (_, i) => {
    const raw = i % 7 === 3;
    return {
        Path: `${folder}/IMG_${2400 + i}.${raw ? 'CR3' : 'JPG'}`,
        ThumbnailPath: '',
        Size: 4_200_000 + i * 13_000,
        TakenAt: '2026-10-04T18:00:00Z',
        TrimStart: 0,
        TrimEnd: 0,
        isRAW: raw,
        RAWFormat: raw ? 'CR3' : '',
    } as unknown as model.Photo;
});

const config = {
    maxConnections: 20,
    thumbnailWorkers: 4,
    scannerWorkers: 2,
    serverIdleTimeoutSec: 60,
    cacheDir: '/Users/sam/.cullsnap',
    autoUpdate: 'notify',
    ratingsInXMP: true, useNativeSips: true,
    exportSidecars: true, exportLiveVideo: true, exportRAW: false, exportDatePrefix: false,
    maxCloudCacheMB: 10240,
    aiScoringEnabled: false,
    aiProvider: '',
    importsDir: '/Users/sam/Pictures/CullSnap Imports',
    keepAIEngineRunning: false,
    probe: {OS: 'darwin', Arch: 'arm64', CPUs: 8, RAMMB: 16384, FDSoftLimit: 4096, FFmpegReady: true, StorageHint: 'SSD'},
} as unknown as app.AppConfig;

function answers(scene: string): Answers {
    return {
        LogFrontendError: () => undefined,
        GetAppConfig: () => config,
        GetAIScoringStatus: () => ({enabled: false, plugins: [], ready: false, hasModels: false}),
        ShouldShowWhatsNew: () => scene === 'whats-new',
        AcknowledgeWhatsNew: () => undefined,
        GetChangelogForCurrentVersion: () =>
            '## [2.4.0] - 2026-10-04\n\n### Features\n\n- Photos open sooner.\n- Ratings are kept when a folder is opened again.',
        GetConnectedDevices: () => scene === 'add-device'
            ? [{serial: '8F3A2C41D07B', name: 'Sam’s phone', type: 'phone'}, {serial: 'CANON-0042', name: 'Canon EOS R6', type: 'camera'}]
            : [],
        GetImportsMove: () => ({
            moved: [],
            pendingPhotos: scene === 'imports-move' ? 128 : 0,
            pendingBytes: 1_300_000_000,
            targetDir: config.importsDir,
            syncProvider: '',
            problems: [],
            running: false,
        }),
        GetRecentFolders: () => [folder, '/Shoots/Studio portraits'],
        SelectDirectory: () => folder,
        GetLayout: () => '',
        SaveLayout: () => undefined,
        // The pictures of the light theme start the page with ?theme=light.
        GetTheme: () => new URLSearchParams(window.location.search).get('theme') ?? 'dark',
        WatchMetrics: () => undefined,
        SaveTheme: () => undefined,
        GetJobs: () => scene === 'work' ? [
            {id: 1, kind: 'export', dir: folder, done: 12, total: 12, unit: 'photos', step: '', state: 'partial', message: 'Exported, 1 photo failed', canStop: false, canPause: false, started: 1, ended: 2},
            {id: 4, kind: 'analysis', dir: `${folder} (2)`, done: 796, total: 1284, unit: 'photos', step: 'scoring', state: 'paused', message: '', canStop: false, canPause: false, started: 1, ended: 2},
            {id: 2, kind: 'analysis', dir: folder, done: 24, total: 60, unit: 'photos', step: 'scoring', state: 'running', message: '', canStop: true, canPause: true, started: 1, ended: 0},
            {id: 3, kind: 'ai-models-download', dir: '', done: 90_000_000, total: 270_000_000, unit: 'bytes', step: '', state: 'running', message: '', canStop: false, canPause: false, started: 1, ended: 0},
        ] : [],
        FolderExists: () => true,
        GetRecentShoots: () => [
            {path: folder, photos: 60, date: '2026-10-04T12:00:00Z', cover: ''},
            {path: '/Shoots/Studio portraits', photos: 214, date: '2026-09-12T12:00:00Z', cover: ''},
            {path: '/Volumes/Card/DCIM', photos: -1, date: '', cover: ''},
        ],
        ShouldShowKeysHint: () => scene === 'keys-hint',
        ScanDirectory: () => photos,
        GetSimilarGroups: () => scene === 'stacks' ? [{shots: [1, 2, 3, 4, 5].map(i => ({
            keep: i === 2, files: [{Path: `${folder}/IMG_240${i}.JPG`}], sidecars: [],
        }))}] : [],
        CheckDedupStatus: () => ({hasDuplicates: false, duplicateCount: 0, duplicates: [], undoCount: 0}),
        PreloadThumbnailsForPhotos: list => list,
        GetExportedStatus: () => ({[photos[3].Path]: true}),
        GetRejected: () => [],
        GetRejectUndoCount: () => 0,
        GetPhotoInfo: () => photos.map((p, i) => ({
            path: p.Path, takenAt: `2026-09-12T10:${String(i).padStart(2, '0')}:00.000`,
            dateFromFile: false, width: 6000, height: 4000, orientation: 1,
        })),
        ReadPhotoInfo: () => undefined,
        GetSelections: () => ({[photos[1].Path]: true, [photos[2].Path]: true}),
        GetRatingFiles: () => ({
            saved: 0, waiting: 0, failed: 0, toDecide: scene === 'rating-question' ? 2 : 0, unsaved: 0, photos: {}, announce: false,
        }),
        ShownRatingQuestion: () => undefined,
        CheckRatingFiles: () => undefined,
        GetRatingsForDirectory: () => ({[photos[1].Path]: 4, [photos[4].Path]: 2}),
        GetAIResults: () => scene === 'people' ? {
            // Without a score, which the grid would draw into the cell.
            scores: [],
            clusters: ['Mira', 'Noah', 'Person 3', 'Person 4'].map((label, i) => ({
                id: i + 1, label, photoCount: 12 - i, representativePath: photos[i].Path, photoPaths: [photos[i].Path],
            })),
            hiddenClusters: [{id: 9, label: 'Person 9', photoCount: 1, representativePath: photos[9].Path, photoPaths: []}],
        } : {scores: [], clusters: [], hiddenClusters: []},
        GetPersonPicture: () => '',
        GetFaceCrops: () => scene === 'people'
            ? [{picture: photos[1].Path, clusterId: 1, x: 0.3, y: 0.3}, {picture: photos[2].Path, clusterId: 0, x: 0.6, y: 0.4}]
            : [],
        GetPhotoAIScore: () => ({detections: []}),
        GetPhotoDetails: path => ({
            path, name: path.slice(path.lastIndexOf('/') + 1), folder, size: 4_200_000, width: 6000, height: 4000,
            takenAt: '2026-10-04T18:00:00.00', dateFromFile: false,
            camera: 'Canon EOS R6', lens: 'RF24-105mm F4 L IS USM', iso: '400', aperture: 'f/4.0', shutter: '1/250s',
            ratingFile: 'saved',
            ai: {
                overall: 0.78, aesthetic: 0.84, composition: 0.72, sharpness: 0.91, face: 0.46, faces: 2, scene: 'harbour',
                description: 'Boats at rest under an evening sky. The mast on the left is cut off.', issues: ['cut off mast'],
            },
        }),
        // A hill in the middle for each curve, a little apart.
        GetHistogram: () => [32, 28, 34, 40].flatMap(peak =>
            Array.from({length: 64}, (_, i) => Math.round(1000 * Math.exp(-(((i - peak) / 12) ** 2))))),
        GetAIStorageInfo: () => ({modelSizeMB: 270, runtimeSizeMB: 40, scoresDBSizeMB: 1, totalMB: 311, modelName: '', runtimeName: ''}),
        GetCacheSizes: () => ({thumbnailBytes: 188_743_680, previewBytes: 41_943_040}),
        GetTokenUsageSummary: () => [],
        SetSetting: () => {},
        GetAIWeights: () => ({aesthetic: 0.25, sharpness: 0.25, face: 0.25, composition: 0.25}),
        GetVLMCustomInstructions: () => '',
        GetVLMDetailedStatus: () => ({
            state: 'not_installed', modelName: '', backend: '', uptime: '', available: false, hardwareTier: '',
            setupIssue: '', restartCount: 0, inferCount: 0, ramUsageMB: 0,
        }),
        GetStaleVLMStatus: () => ({stale: false, staleFolders: [], currentPrompt: 1}),
        GetVLMRankingsForFolder: () => [],
        SelectExportDirectory: () => '/Users/sam/Desktop',
        GetExportPlace: () => ({destination: '/Users/sam/Desktop', folderExists: false, missing: false, freeBytes: 214_000_000_000}),
        EstimateExport: (paths, options) => ({
            picked: {files: paths.length, bytes: paths.length * 4_200_000},
            sidecars: {files: options.sidecars ? 2 : 0, bytes: options.sidecars ? 12_000 : 0},
            liveVideos: {files: 0, bytes: 0},
            raws: {files: options.raw ? 1 : 0, bytes: options.raw ? 28_000_000 : 0},
        }),
        GetAboutInfo: () => ({
            version: 'v2.4.0',
            goVersion: 'go1.26',
            wailsVersion: 'v2',
            sqliteVersion: '3',
            ffmpegVersion: '7.1',
            license: 'AGPL-3.0',
            repo: 'https://github.com/Abhishekmitra-slg/CullSnap',
            contributors: [],
        }),
        GetCloudSources: () => [
            {providerID: 'google_drive', displayName: 'Google Drive', isAvailable: true, isConnected: false},
        ],
        GetCacheStats: () => ({totalBytes: 524_288_000, albumCount: 2, limitBytes: 10_737_418_240}),
        ListCachedAlbums: () => [],
        GetImportsStatus: () => ({
            dir: config.importsDir, isDefault: true, exists: true, syncProvider: '', problem: '',
            totalBytes: 0, deviceStats: {}, devicePaths: {}, earlierDirs: [],
        }),
    };
}

/** Puts the stand-in where the generated bindings look for Go and the runtime. */
export function installFakeBackend(scene: string): void {
    const prepared = answers(scene) as Record<string, ((...args: unknown[]) => unknown) | undefined>;
    const App = new Proxy({}, {
        get: (_, name: string) => async (...args: unknown[]) => {
            const answer = prepared[name];
            if (!answer) {
                const message = `gallery: no answer prepared for ${name}`;
                console.error(message);
                throw new Error(message);
            }
            return answer(...args);
        },
    });
    // Events never arrive: each scene is whole from the answers alone.
    const runtime = new Proxy({}, {
        get: (_, name: string) => (name.startsWith('EventsOn') ? () => () => {} : () => Promise.resolve()),
    });
    Object.assign(window, {go: {app: {App}}, runtime});
}
