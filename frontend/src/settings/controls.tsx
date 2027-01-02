import { useEffect, useState, type ReactNode } from 'react';
import { GetCacheSizes, OpenLog, ResetAppConfig } from '../../wailsjs/go/app/App';
import type {AppConfig, CacheSizes} from '../backend';
import { Assistants } from '../assistant/setup/Assistants';
import { DescribeWith, ProviderList } from '../cloudai/DescribeWith';
import type { Providers } from '../cloudai/providers';
import { CELL } from '../grid/gridLayout';
import { CANVAS_CHOICES, type Canvas } from '../loupe/canvas';
import { themeChoices, type ThemeChoice } from '../theme';
import { AlertDialog } from '../ui/AlertDialog/AlertDialog';
import { Button } from '../ui/Button/Button';
import { Select } from '../ui/Select/Select';
import { Slider as SizeControl } from '../ui/Slider/Slider';
import { AIData, AIRecordExport, AIStorage, Engine, ModelDownload, Weights } from './ai';
import { AIOverview } from './AIOverview';
import { TokenUse } from '../usage/TokenUse';
import { Instructions } from './Instructions';
import { CloudAlbums } from './CloudAlbums';
import { Diagnostics } from './Diagnostics';
import { formatBytes, Slider, Switch, type Labels } from './fields';
import { ImportsFolder } from './ImportsFolder';
import type { ConfigKey, SectionId, SettingId } from './settings';
import { messageOf } from './useSettings';
import styles from './settings.module.css';
import { ConnectedPrograms } from '../connect/ConnectedPrograms';

export interface Context {
    config: AppConfig;
    labels: Labels;
    save: (key: ConfigKey, value: string | number | boolean) => Promise<void>;
    report: (id: string, change: () => Promise<unknown>) => Promise<boolean>;
    /** After a reset or a deletion: loads the settings and what is on disk again. */
    refresh: () => void;
    version: number;
    theme: ThemeChoice;
    onThemeChange: (theme: ThemeChoice) => void;
    pairs: boolean;
    onPairs: (pairs: boolean) => void;
    advance: boolean;
    onAdvance: (advance: boolean) => void;
    strip: boolean;
    onStrip: (strip: boolean) => void;
    canvas: Canvas;
    onCanvas: (canvas: Canvas) => void;
    cellSize: number;
    onCellSize: (size: number) => void;
    onOpenAbout: () => void;
    onOpenWhatsNew: () => void;
    setupAIOpen: boolean;
    onSetUpAI: () => void;
    providers: Providers;
    photoPath: string;
    goTo: (section: SectionId) => void;
}

type ConfigSwitch = 'ratingsInXMP' | 'exportSidecars' | 'exportLiveVideo' | 'exportRAW' | 'exportDatePrefix' | 'aiScoringEnabled' | 'keepAIEngineRunning';

const toggle = (key: ConfigSwitch) => ({ config, labels, save }: Context) =>
    <Switch labels={labels} checked={config[key]} onChange={checked => void save(key, checked)} />;

const workers = (key: 'maxConnections' | 'thumbnailWorkers' | 'scannerWorkers', min: number, max: number) =>
    ({ config, labels, save }: Context) =>
        <Slider labels={labels} min={min} max={max} value={config[key]} onCommit={value => void save(key, value)} />;

const updateChoices = [
    { value: 'off', label: 'Off' },
    { value: 'notify', label: 'Notify only' },
    { value: 'auto', label: 'Auto-update' },
];

function NativeDecoder({ config, labels, save }: Context) {
    const [asked, setAsked] = useState(false);
    return (
        <>
            <Switch labels={labels} checked={config.useNativeSips}
                onChange={checked => { if (checked) void save('useNativeSips', true); else setAsked(true); }} />
            {!config.useNativeSips && <div className={styles.warning}>Slower decoding is in use.</div>}
            {asked && (
                <AlertDialog
                    title="Decode HEIC photos with FFmpeg?"
                    description="FFmpeg is 3 to 5 times slower than the native macOS decoder, so thumbnails of HEIC photos take much longer."
                    confirmLabel="Use FFmpeg"
                    onConfirm={() => { setAsked(false); void save('useNativeSips', false); }}
                    onClose={() => setAsked(false)}
                />
            )}
        </>
    );
}

function CacheSizes({ version }: { version: number }) {
    const [sizes, setSizes] = useState<CacheSizes | null>(null);
    useEffect(() => {
        GetCacheSizes().then(setSizes).catch(e => console.error('[settings] failed to measure the cache:', e));
    }, [version]);
    if (!sizes) return <div className={styles.muted}>Measuring…</div>;
    return (
        <div className={styles.block}>
            <div>Thumbnails: {formatBytes(sizes.thumbnailBytes)}</div>
            <div>Prepared pictures: {formatBytes(sizes.previewBytes)}</div>
            <div className={styles.muted}>Both are made again when they are needed.</div>
        </div>
    );
}

function SystemInfo({ config }: Context) {
    const probe = config.probe;
    return (
        <div className={styles.facts}>
            <span>OS</span><span>{probe.OS} / {probe.Arch}</span>
            <span>CPU cores</span><span>{probe.CPUs}</span>
            <span>Memory</span><span>{probe.RAMMB} MB</span>
            <span>FFmpeg</span><span>{probe.FFmpegReady ? 'Available' : 'Not found'}</span>
            <span>Storage</span><span>{probe.StorageHint}</span>
        </div>
    );
}

function Reset({ refresh }: Context) {
    const [asked, setAsked] = useState(false);
    const [problem, setProblem] = useState<string | null>(null);
    const reset = async () => {
        setAsked(false);
        setProblem(null);
        try {
            await ResetAppConfig();
        } catch (e) {
            console.error('[settings] failed to reset the settings:', e);
            setProblem(messageOf(e));
        }
        refresh();
    };
    return (
        <div className={styles.block}>
            <div className={styles.buttons}>
                <Button size="small" onClick={() => setAsked(true)}>Reset settings…</Button>
            </div>
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
            {asked && (
                <AlertDialog
                    danger
                    title="Reset the settings to their defaults?"
                    description="This includes the choice of description model, score weights and your instructions. The imports folder, the theme and whether ratings are saved beside photos stay as they are. Your photos are not touched."
                    confirmLabel="Reset"
                    onConfirm={() => void reset()}
                    onClose={() => setAsked(false)}
                />
            )}
        </div>
    );
}

/** The control of every setting in settings.ts. */
export const CONTROLS: Record<SettingId, (context: Context) => ReactNode> = {
    ratingsInXMP: toggle('ratingsInXMP'),
    autoUpdate: ({ config, save }) =>
        <Select label="When a new version is out" options={updateChoices} value={config.autoUpdate} onChange={value => void save('autoUpdate', value)} />,
    // Saved with the layout of the window, as it is also set below the photo.
    advance: ({ labels, advance, onAdvance }) => <Switch labels={labels} checked={advance} onChange={onAdvance} />,
    about: ({ onOpenAbout }) => <Button size="small" onClick={onOpenAbout}>About CullSnap</Button>,
    whatsNew: ({ onOpenWhatsNew }) => <Button size="small" onClick={onOpenWhatsNew}>Show what’s new</Button>,
    logs: () => <Button size="small" onClick={() => void OpenLog()}>Open logs</Button>,
    theme: ({ theme, onThemeChange }) => <Select label="Theme" options={themeChoices} value={theme} onChange={onThemeChange} />,
    // Part of the layout of the window, which saves it, as is the size.
    pairs: ({ labels, pairs, onPairs }) => <Switch labels={labels} checked={pairs} onChange={onPairs} />,
    strip: ({ labels, strip, onStrip }) => <Switch labels={labels} checked={strip} onChange={onStrip} />,
    canvas: ({ canvas, onCanvas }) => <Select label="Background" options={CANVAS_CHOICES} value={canvas} onChange={onCanvas} />,
    photoSize: ({ cellSize, onCellSize }) =>
        <SizeControl label="Photo size" min={CELL.min} max={CELL.max} step={CELL.step} value={cellSize} onChange={onCellSize} />,
    importsDir: () => <ImportsFolder />,
    exportSidecars: toggle('exportSidecars'),
    exportLiveVideo: toggle('exportLiveVideo'),
    exportRAW: toggle('exportRAW'),
    exportDatePrefix: toggle('exportDatePrefix'),
    // Says itself what it does: a bare box under the heading did not.
    aiScoringEnabled: ({ config, labels, save }) => (
        <label className={styles.check}>
            <input type="checkbox" className={styles.switch} aria-describedby={labels['aria-describedby']}
                checked={config.aiScoringEnabled} onChange={e => void save('aiScoringEnabled', e.target.checked)} />
            Turn on AI analysis
        </label>
    ),
    aiDescribeWith: ({ config, providers, labels, setupAIOpen, onSetUpAI, goTo }) => (
        <DescribeWith providers={providers} labels={labels} scoring={config.aiScoringEnabled}
            setupOpen={setupAIOpen} onSetUp={onSetUpAI} onManage={() => goTo('aiProviders')} />
    ),
    aiOverview: ({ config, providers, version, goTo }) =>
        <AIOverview key={version} enabled={config.aiScoringEnabled} providers={providers.data} goTo={goTo} />,
    aiProviders: ({ config, providers, photoPath }) =>
        <ProviderList providers={providers} photoPath={photoPath} scoring={config.aiScoringEnabled} />,
    aiRecord: () => <AIRecordExport />,
    aiModels: () => <ModelDownload />,
    aiEngine: ({ setupAIOpen, onSetUpAI }) => <Engine setupOpen={setupAIOpen} onSetUp={onSetUpAI} />,
    keepAIEngineRunning: toggle('keepAIEngineRunning'),
    aiWeights: ({ report }) => <Weights report={report} />,
    aiInstructions: ({ report, labels }) => <Instructions report={report} labels={labels} />,
    aiTokens: ({ version }) => <TokenUse key={version} />,
    connectedPrograms: () => <ConnectedPrograms />,
    assistants: ({ photoPath }) => <Assistants photoPath={photoPath} />,
    aiData: ({ refresh }) => <AIData onDeleted={refresh} />,
    maxCloudCacheMB: ({ config, labels, save }) =>
        <Slider labels={labels} min={1} max={50} value={Math.round(config.maxCloudCacheMB / 1024)} format={gb => `${gb} GB`}
            onCommit={gb => void save('maxCloudCacheMB', gb * 1024)} />,
    // Its figures include the limit above.
    cloudAlbums: ({ config }) => <CloudAlbums key={config.maxCloudCacheMB} />,
    cacheSizes: ({ version }) => <CacheSizes version={version} />,
    aiStorage: ({ version }) => <AIStorage version={version} />,
    useNativeSips: context => <NativeDecoder {...context} />,
    maxConnections: workers('maxConnections', 10, 50),
    thumbnailWorkers: workers('thumbnailWorkers', 2, 8),
    scannerWorkers: workers('scannerWorkers', 1, 4),
    systemInfo: context => <SystemInfo {...context} />,
    metrics: () => <Diagnostics />,
    reset: context => <Reset {...context} />,
};
