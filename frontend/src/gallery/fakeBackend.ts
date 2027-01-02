// A stand-in for the Go backend and the Wails runtime. The generated bindings run
// unchanged against it. A call without a prepared answer fails, so that a screen
// which starts calling something new can't be pictured half empty by mistake.
import type * as backend from '../../wailsjs/go/app/App';
import type {AppConfig, Photo} from '../backend';
import {mediaURL} from './mediaURL';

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
    } as unknown as Photo;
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
} as unknown as AppConfig;

// The run sheet and the run it starts, with a provider chosen.
function runAnswers(scene: string): Answers {
    if (!scene.startsWith('run')) return {};
    const estimate = {
        id: 'ticket', providerID: 'openai-1a2b3c', provider: 'OpenAI', host: 'api.openai.com', model: 'gpt-6-luna',
        photos: 1240, rejected: 35, videos: 0, groups: 90, described: 70, otherModel: 0, otherText: 0,
        missingPhotos: 1240, pickedPhotos: 212, shownPhotos: 40, allPhotos: 1310, priced: true, local: false,
        expectedUSD: 0.35, capUSD: 0.72, expectedTokens: 2_100_000, capTokens: 0, limitUSD: 5, monthLeftUSD: 4.58,
        spentUSD: 0.42, limitTokens: 0, monthLeftTokens: 0, spentTokens: 0, enough: 0, problem: '', reason: '',
    };
    return {
        GetAppConfig: () => ({...config, aiScoringEnabled: true, aiProvider: 'openai-1a2b3c'}),
        GetAIScoringStatus: () => ({enabled: true, plugins: [{name: 'local', available: true}], ready: true, hasModels: true}),
        EstimateCloudRun: () => scene === 'run-low' ? {...estimate, enough: 400, capUSD: 0.11, monthLeftUSD: 0.11, spentUSD: 4.89}
            : scene === 'run-unpriced' ? {
                ...estimate, priced: false, expectedUSD: 0, capUSD: 0, expectedTokens: 1_900_000, capTokens: 4_200_000,
                limitUSD: 0, monthLeftUSD: 0, limitTokens: 10_000_000, monthLeftTokens: 8_000_000,
            } : estimate,
    };
}

// The own-keys screens. No provider is set up in any other scene.
function aiAnswers(scene: string): Answers {
    if (!scene.startsWith('ai')) {
        return {
            GetAIProviders: () => ({profiles: [], providers: [], active: 'local'}),
            GetVLMDetailedStatus: () => ({state: 'off', modelName: '', backend: ''}),
        };
    }
    const provider = (changes: object) => ({
        id: 'openai-1a2b3c', profile: 'openai', name: 'OpenAI', host: 'api.openai.com', model: 'gpt-6-luna',
        baseURL: 'https://api.openai.com/v1', plainHTTP: false, auth: 'bearer', keyState: 'set', keyHint: '1234',
        tested: false, consented: false, active: false, priceIn: '0.1', priceOut: '0.5', priceSource: 'bundled',
        priceDate: '2026-10-01', limitUSD: 5, limitTokens: 2_000_000, spentUSD: 0.42, spentTokens: 2_100_000, local: false,
        ...changes,
    });
    const profile = (id: string, name: string) => ({
        id, name, baseURL: '', baseURLFixed: id !== 'custom', needsKey: id !== 'custom',
        keyPage: 'https://example.com/keys', privacyPage: 'https://example.com/privacy', notes: [],
    });
    const model = (id: string, why: string, pictures: string, priceIn: string, priceOut: string) =>
        ({id, name: id, why, pictures, priceIn, priceOut, priceSource: 'bundled'});
    const tested = scene === 'ai' || scene === 'ai-off' || scene === 'ai-consent';
    return {
        GetAIProviders: () => ({
            profiles: [profile('openai', 'OpenAI'), profile('gemini', 'Google Gemini'), profile('custom', 'Custom')],
            providers: scene === 'ai-new' ? [] : scene === 'ai' || scene === 'ai-off' ? [
                provider({tested: true, consented: true, active: true}),
                provider({id: 'gemini-4d5e6f', profile: 'gemini', name: 'Google Gemini', model: 'gemini-3.1-flash-lite', tested: true, spentUSD: 0, limitUSD: 0, keyHint: '9f0c'}),
            ] : [provider({tested})],
            active: scene === 'ai' || scene === 'ai-off' ? 'openai-1a2b3c' : 'local',
        }),
        ListAIModels: () => [
            model('gpt-6-luna', 'cheapest', 'yes', '0.1', '0.5'),
            model('gpt-6.1-terra', 'stronger', 'yes', '1', '5'),
            model('text-embedding-3', '', 'no', '', ''),
        ],
        TestAIProvider: () => scene === 'ai-failing'
            ? {works: false, seconds: 0, problem: 'OpenAI refused the key', kind: 'key', quote: 'Incorrect API key provided.'}
            : {works: true, seconds: 2.1, problem: '', quote: ''},
        CancelAITest: () => undefined,
        GetAIConsent: () => ({
            version: 1, name: 'OpenAI', host: 'api.openai.com', local: false, privacyPage: 'https://openai.com/policies/',
            sent: ['picture', 'measurements', 'earlierScores', 'instructions'],
            notSent: ['original', 'names', 'dateAndPlace', 'camera', 'people'], notes: [],
            sample: {src: mediaURL(photos[0].Path), width: 1024, height: 683, bytes: 178_000},
        }),
    };
}

// The person's own programs. Elsewhere the backend refuses, as it does while connecting is off.
function programAnswers(scene: string): Answers {
    if (scene !== 'programs') return {GetConnections: () => Promise.reject(new Error('connecting is off'))};
    const row = (group: string, value: string, choices: string[] = ['off', 'ask']) => ({group, value, choices});
    const rows = [
        row('lists', 'allow', ['off', 'allow']), row('photos', 'allow', ['off', 'allow']), row('faces', 'allow', ['off', 'allow']),
        row('analysis', 'allow', ['off', 'allow']), row('marks', 'ask'), row('people', 'ask'), row('settings', 'ask'),
        row('move', 'ask'), row('export', 'ask'), row('open', 'ask'), row('bring', 'ask'), row('paid', 'ask'),
    ];
    const program = {id: 'c4k2p9q', name: 'Claude Code', program: 'claude-code', paused: false, lastUsed: '2026-10-03T09:00:00Z', folders: 'shown', picked: [], rows};
    return {
        GetConnections: () => ({elsewhere: false, programs: [
            program,
            {...program, id: 'c7m3x2a', name: 'Nightly backup', program: 'script', paused: true, folders: 'picked', picked: ['/Users/sam/Pictures/2026']},
            {...program, id: 'c9t1b5e', name: 'Cursor', program: 'cursor', lastUsed: ''},
        ]}),
        GetConnectionConsent: () => ({
            version: 1,
            sees: [
                'Small copies of the photos', 'Close-ups of faces at full detail', 'Which photos show the same person, without names',
                'For each photo the kind of file, its size, when it was taken and its exposure',
                'Your picks, rejects and stars, and which photos you exported',
                'Scores and descriptions from AI analysis, groups of similar shots and the number of faces',
                'Your instructions for judging photos', 'File names and file paths',
            ],
            notes: [
                'It can also see the dates and photo counts of your other recent folders, without their names.',
                'People in the photos can be recognised. If these are a client\'s photos, check that you may share them.',
                'This lets a program you run yourself use CullSnap. CullSnap can\'t see what else that program does or where it sends your photos.',
            ],
        }),
        GetConnectionEntry: () => ({kind: 'command', text: "claude mcp add --scope user cullsnap -- '/Users/sam/.local/bin/cullsnap' mcp --connection c4k2p9q"}),
        GetCommandInstall: () => ({state: 'installed', path: '/Users/sam/.local/bin/cullsnap', removable: true, onPath: false}),
    };
}

// The separate programs of Settings. Elsewhere the backend refuses, as it does while they are off.
// Suggestions about the first photos: ones that fit, and one that would change
// a mark the person made.
function suggestedRows() {
    const row = (i: number, changes: object) => ({
        path: photos[i].Path, setFlag: true, flagTo: 'pick', setStars: false, starsTo: 0, flag: 'none', stars: 0,
        reason: 'Sharp, and everyone is looking at the camera.', choice: '', state: 'open', status: 'fits', ...changes,
    });
    return [
        row(1, {}),
        row(2, {flagTo: 'reject', reason: 'The nearest face is out of focus.'}),
        row(3, {setStars: true, starsTo: 4, setFlag: false, reason: 'The best light of the set.'}),
        row(4, {status: 'yours', flag: 'reject', reason: 'Sharper than the one before it.'}),
    ];
}

// CullSnap's own assistant on a provider whose model passed the check, before
// the person agreed.
function ownAssistantAnswers(): Answers {
    return {
        GetAgents: () => [],
        FindAgents: () => [],
        GetOwnAssistant: () => ({
            providers: [{id: 'openai', name: 'OpenAI', model: 'gpt-6-luna', tested: true}], providerID: 'openai',
            model: 'gpt-6-luna', sendsTo: 'api.openai.com', tested: true, agreed: false, limitUSD: 0.5, priced: true,
        }),
        GetOwnAssistantConsent: () => ({
            version: 1, name: 'OpenAI', host: 'api.openai.com', local: false, privacyPage: 'https://openai.com/policies/',
            sent: ['pictures', 'faces', 'people', 'exposure', 'marks', 'ai', 'instructions', 'conversation'],
            notSent: ['original'], notes: [], sample: {src: mediaURL(photos[0].Path), width: 1024, height: 683, bytes: 178_000},
        }),
    };
}

function agentAnswers(scene: string): Answers {
    // CullSnap's own assistant is hidden until it has been tried with a real key.
    const own = {GetOwnAssistant: () => Promise.reject(new Error('not offered yet'))};
    if (scene === 'assistants-own') return ownAssistantAnswers();
    if (!scene.startsWith('assistants')) return {...own, GetAgents: () => Promise.reject(new Error('assistants are off'))};
    const agent = (changes: object) => ({
        id: 'codex', name: 'Codex', publisher: 'OpenAI', sendsTo: 'OpenAI', version: '0.128.0', state: 'available',
        setUp: false, held: false, offered: true, leftovers: false, path: '', updated: false, tooOld: false,
        newerThanTried: false, versionUnknown: false, custom: false, ...changes,
    });
    return {
        ...own,
        GetAgents: () => [
            agent({}),
            agent({id: 'gemini', name: 'Gemini CLI', publisher: 'Google', sendsTo: 'Google', state: 'installed', setUp: true}),
            agent({id: 'claude', name: 'Claude', publisher: 'Anthropic', sendsTo: 'Anthropic', held: true, offered: false}),
        ],
        GetOpenProposals: () => (scene === 'assistants-review' ? [{run: 7}] : []),
        GetProposal: () => ({run: 7, folder, by: 'Gemini CLI', rows: suggestedRows()}),
        SetProposalChoices: () => undefined,
        FindAgents: () => [],
        InstallAgent: () => undefined,
        GetAgentAgreement: () => ({
            id: 'codex', name: 'Codex', publisher: 'OpenAI', version: '0.128.0', agreement: 'a1',
            summary: 'CullSnap downloads Codex from npm and keeps it in its own folder.',
            license: 'Apache License 2.0\n\nTerms of use apply to the service behind it.',
            links: [{title: 'Terms of use', url: 'https://openai.com/policies/'}],
            downloadMB: 180, diskMB: 420, folder: '/Users/sam/.cullsnap/agents/codex',
            command: 'npm install -g @openai/codex', needs: 'Node.js 22 or later', held: false, offered: true,
        }),
        GetAgentConsent: () => ({
            version: 1, name: 'Codex', publisher: 'OpenAI', sendsTo: 'OpenAI',
            sees: ['pictures', 'faces', 'people', 'exposure', 'marks', 'ai', 'instructions'],
            canStill: 'Codex keeps one way of its own to change files. CullSnap starts it in an empty folder, not in your photos, and tells it not to write anywhere. Codex enforces that itself.',
            stillSends: 'CullSnap has switched off Codex\'s usage reports. When it starts, Codex still asks OpenAI which of its features to use, and sends a random number for this installation, your system and its version, Codex\'s version, and how you signed in. CullSnap can\'t switch this off.',
            custom: false, unchecked: false, storedKeys: true,
            sample: {src: mediaURL(photos[0].Path), width: 1024, height: 683, bytes: 178_000},
        }),
    };
}

// A month with a provider near its budget and the engine of this computer.
function usageAnswer(scene: string) {
    const month = {month: '2026-12', months: ['2026-12', '2026-11']};
    if (!scene.startsWith('ai-usage')) return {...month, lines: [], budgets: [], runs: []};
    // Calm, near the budget, and used up.
    const spent = scene === 'ai-usage-calm' ? 0.42 : scene === 'ai-usage-out' ? 5 : 4.1;
    const line = (kind: string, source: string, model: string, input: number, output: number, costUSD: number) => ({
        kind, sourceID: kind === 'key' ? 'openai-1a2b3c' : '', source, model, requests: 412, photos: 380,
        inputTokens: input, outputTokens: output, totalTokens: input + output || 310_000, costUSD, costKnown: true,
    });
    const paid = line('key', 'OpenAI', 'gpt-6-luna', 1_920_000, 180_000, spent);
    return {
        ...month,
        lines: [paid, line('local', 'CullSnap’s model', 'gemma-4-e4b-it', 0, 0, 0)],
        budgets: [{sourceID: 'openai-1a2b3c', source: 'OpenAI', spentUSD: spent, limitUSD: 5, spentTokens: 2_100_000, limitTokens: 0}],
        runs: [{...paid, ended: 1_798_000_000}],
        lastRun: paid,
    };
}

function answers(scene: string): Answers {
    return {
        LogFrontendError: () => undefined,
        ...aiAnswers(scene),
        GetAppConfig: () => scene.startsWith('ai') && scene !== 'ai-off' ? {...config, aiScoringEnabled: true} : config,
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
        GetJobs: () => scene === 'run-sending' ? [
            {id: 5, kind: 'analysis', dir: folder, done: 120, total: 1240, unit: 'photos', step: 'describe', state: 'running', message: '', canStop: true, canPause: true, destination: 'OpenAI', started: 1, ended: 0},
        ] : scene === 'work' ? [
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
            // As the backend answers with the picks and stars below: marked photos stay.
            keep: i === 1 || i === 2 || i === 4, reason: i === 1 ? 'Your pick' : '', files: [{Path: `${folder}/IMG_240${i}.JPG`}], sidecars: [],
        }))}] : [],
        CheckDedupStatus: () => ({hasDuplicates: false, duplicateCount: 0, duplicates: [], undoCount: 0}),
        PreloadThumbnailsForPhotos: list => list,
        GetExportedStatus: () => ({[photos[3].Path]: true}),
        GetRejected: () => [],
        GetOpenProposals: () => [],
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
        // Two faces in thumbnail pixels, one near a corner, so that at 100% it lies outside the view.
        GetPhotoAIScore: () => ({detections: scene === 'face-boxes' ? [
            {bboxX: 30, bboxY: 30, bboxW: 6, bboxH: 6, eyeSharpness: 0.9},
            {bboxX: 260, bboxY: 180, bboxW: 6, bboxH: 6, eyeSharpness: 0.6},
        ] : []}),
        GetPhotoHistory: () => [],
        GetAIRuns: () => [],
        GetPhotoDetails: path => ({
            path, name: path.slice(path.lastIndexOf('/') + 1), folder, size: 4_200_000, width: 6000, height: 4000,
            takenAt: '2026-10-04T18:00:00.00', dateFromFile: false,
            camera: 'Canon EOS R6', lens: 'RF24-105mm F4 L IS USM', iso: '400', aperture: 'f/4.0', shutter: '1/250s',
            ratingFile: 'saved',
            ai: {
                overall: 0.78, aesthetic: 0.84, composition: 0.72, sharpness: 0.91, face: 0.46, faces: 2, scene: 'harbour',
                description: 'Boats at rest under an evening sky. The mast on the left is cut off.', issues: ['cut off mast'],
                measured: {kind: 'own', name: 'CullSnap', model: '', at: Date.UTC(2026, 9, 5, 12)},
            },
        }),
        // A hill in the middle for each curve, a little apart.
        GetHistogram: () => [32, 28, 34, 40].flatMap(peak =>
            Array.from({length: 64}, (_, i) => Math.round(1000 * Math.exp(-(((i - peak) / 12) ** 2))))),
        GetAIStorageInfo: () => ({modelSizeMB: 270, runtimeSizeMB: 40, scoresDBSizeMB: 1, totalMB: 311, modelName: '', runtimeName: ''}),
        GetCacheSizes: () => ({thumbnailBytes: 188_743_680, previewBytes: 41_943_040}),
        GetAIUsage: () => usageAnswer(scene),
        SetSetting: () => {},
        GetAIWeights: () => ({aesthetic: 0.25, sharpness: 0.25, face: 0.25, composition: 0.25}),
        GetVLMCustomInstructions: () => scene === 'ai-instructions' || scene === 'ai-prompt'
            ? 'Prefer photos with natural light. Penalise motion blur and closed eyes.' : '',
        CheckInstructions: text => ({
            kept: text, dropped: [], localCharacters: 0, tokensPerPhoto: Math.ceil(text.length / 4),
            usdPerThousandPhotos: Math.ceil(text.length / 4) * 0.0001, priced: scene === 'ai-instructions',
        }),
        // As long as the real ones (internal/vlm/prompt.go), so that the dialog is pictured as it is used.
        GetPromptPreview: step => ({
            system: 'You are CullSnap\'s photo analysis engine. Your job is to evaluate photographs for quality and help photographers identify their best shots.\n\nRules:\n- Score all numeric fields from 0.0 to 1.0. Use the full range: 0.0 is unusable, 0.5 is average, 1.0 is exceptional.\n- Be concise and specific. Avoid generic praise.\n- Report at most 3 issues per photo. Only include real, observable problems.\n- Always respond with valid JSON matching the schema provided. Do not include markdown code fences or extra text.\n- Differentiate quality decisively — do not cluster all scores near 0.7.',
            yours: 'Prefer photos with natural light. Penalise motion blur and closed eyes.',
            message: step === 'describe'
                ? 'Evaluate this photograph.\nDetected faces: 1\nSharpness score: 0.75\n\nRespond with JSON matching this schema exactly:\n{\n  "aesthetic": <float 0-1>,\n  "composition": <float 0-1>,\n  "expression": <float 0-1>,\n  "technical_quality": <float 0-1>,\n  "scene_type": <string>,\n  "issues": [<string>, ...],\n  "explanation": <string>\n}'
                : 'Compare 2 photographs and rank them from best to worst.',
        }),
        GetVLMDetailedStatus: () => ({
            state: 'not_installed', modelName: '', backend: '', uptime: '', available: false, hardwareTier: '',
            setupIssue: '', restartCount: 0, inferCount: 0, ramUsageMB: 0,
        }),
        GetMarkMakers: () => [],
        GetStaleVLMStatus: () => ({stale: false, staleFolders: [], currentPrompt: 1}),
        GetVLMRankingsForFolder: () => [],
        GetLatestFaceMerge: () => ({into: 0, name: ''}),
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
        ...runAnswers(scene),
        ...agentAnswers(scene),
        ...programAnswers(scene),
        ...askedAnswers(scene),
    };
}

// Two requests of connected programs, made five minutes and two hours ago.
function askedAnswers(scene: string): Answers {
    if (scene !== 'asked') return {GetAgentRequests: () => []};
    const request = (id: string, kind: string, from: string, title: string, reason: string, minutes: number) => {
        const made = Date.now() - minutes * 60_000;
        return {
            turn: 0, id, state: 'open', kind, folder: '/Users/sam/Pictures/Harbour', from, title, reason,
            made: new Date(made).toISOString(), ends: new Date(made + 24 * 3_600_000).toISOString(),
        };
    };
    return {
        GetAgentRequests: () => [
            request('r1', 'rejects', 'Nightly sort', 'Nightly sort asks to move 3 rejected photos aside.', 'These three are out of focus.', 120),
            request('r2', 'export', 'Claude Code', 'Claude Code asks to export 12 photos.', 'You wanted the picks for the client.', 5),
        ],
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
