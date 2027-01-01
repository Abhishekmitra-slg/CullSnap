// How the window names and orders background work.
import { sendingTo } from './aiWords';
import { formatCount } from './numbers';

const NAMES: Record<string, string> = {
    analysis: 'AI analysis',
    assistant: 'Assistant',
    'assistant-install': 'Installing an assistant',
    export: 'Export',
    import: 'Import',
    duplicates: 'Similar shots',
    'duplicate-move': 'Moving similar shots',
    'duplicate-undo': 'Putting photos back',
    rejects: 'Moving rejects',
    'rejects-undo': 'Putting rejects back',
    'cloud-download': 'Cloud download',
    'ai-models-download': 'Downloading face and sharpness models',
    'vlm-model-download': 'Downloading the description model',
    'ffmpeg-download': 'Video tools download',
    'imports-move': 'Moving earlier imports',
    scan: 'Reading folder',
    dates: 'Reading capture times',
    thumbnails: 'Thumbnails',
};

// Most important first, for the status line. NAMES is written in this order.
const ORDER = Object.keys(NAMES);

export function jobName(kind: string): string {
    return NAMES[kind] ?? 'Background work';
}

export function jobRank(kind: string): number {
    const rank = ORDER.indexOf(kind);
    return rank < 0 ? ORDER.length : rank;
}

// The steps of an analysis. Other jobs name files or nothing as their step.
const STEPS: Record<string, string> = {
    scanning: 'Scanning photos',
    filtering: 'Filtering candidates',
    scoring: 'Scoring photos',
    clustering: 'Grouping faces',
    describe: 'Describing photos',
    rank: 'Ranking photos',
};

export function stepText(kind: string, step: string): string {
    return kind === 'analysis' ? STEPS[step] ?? '' : '';
}

// These run at every opening of a folder: too often to be told, or kept once done.
const ROUTINE = new Set(['scan', 'thumbnails', 'dates']);

export function isRoutine(kind: string): boolean {
    return ROUTINE.has(kind);
}

/** "about 40 s left", "about 3 min left". */
export function timeLeftText(seconds: number): string {
    return seconds < 60 ? `about ${Math.ceil(seconds)} s left` : `about ${Math.ceil(seconds / 60)} min left`;
}

/** What Done and Total say, or '' while nothing is known. */
export function amountText(done: number, total: number, unit: string): string {
    if (total <= 0) return '';
    if (unit === 'bytes') return `${Math.round(done / 1e6)} of ${Math.round(total / 1e6)} MB`;
    return `${formatCount(done)} of ${formatCount(total)}`;
}

/** What a job says while it sends photos out: "Describing photos · sending to OpenAI · 120 of 1,240". */
export function sendingText(job: {kind: string; step: string; destination?: string; done: number; total: number; unit: string}): string {
    const doing = stepText(job.kind, job.step) || jobName(job.kind);
    return [doing, sendingTo(job.destination ?? ''), amountText(job.done, job.total, job.unit)].filter(Boolean).join(' · ');
}
