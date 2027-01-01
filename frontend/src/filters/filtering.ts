// Which photos the chips leave and in which order. Pure, so that every rule is a
// row of a test table.

import type {FaceCluster, MarkMaker, Photo} from '../backend';

/** What the AI analysis found out about each photo, by path. */
export type Scores = Record<string, { score: number; faceCount: number }>;

export type StarFilter = { mode: 'any' } | { mode: 'atLeast' | 'exactly'; stars: number } | { mode: 'none' };
export type FlagFilter = 'any' | 'picked' | 'unreviewed' | 'rejected';
export type TypeFilter = 'any' | 'raw' | 'jpeg' | 'video';
/** Who gave a mark: 'you', an assistant or a connected program. */
export type MakerFilter = 'any' | 'person' | 'assistant' | 'connection';
export type Order = 'time' | 'name' | 'stars' | 'score';

export interface Filters {
    stars: StarFilter;
    flag: FlagFilter;
    type: TypeFilter;
    exported: boolean;
    hasFaces: boolean;
    /** Ids of people; empty shows every photo. */
    people: number[];
    /** From 0 to 100; 0 shows every photo, also those without a score. */
    minScore: number;
    /** The photos of one AI run; empty shows every photo. */
    run: readonly string[];
    markedBy: MakerFilter;
}

export const NO_FILTERS: Filters = {
    stars: { mode: 'any' }, flag: 'any', type: 'any', exported: false, hasFaces: false, people: [], minScore: 0, run: [], markedBy: 'any',
};

/** What is known about the photos, by path. */
export interface Facts {
    picked: ReadonlySet<string>;
    rejected: ReadonlySet<string>;
    exported: ReadonlySet<string>;
    ratings: Record<string, number>;
    scores: Scores;
    people: FaceCluster[];
    /** The photos that stand for a RAW file as well, by path. */
    withRAW?: ReadonlyMap<string, unknown>;
    /** Who gave the marks that a photo has now. */
    makers?: Readonly<Record<string, MarkMaker>>;
}

export type Group = keyof Filters;

/** How many photos each choice of a chip would leave, given the other chips. */
export interface Counts {
    /** With i + 1 stars or more. */
    atLeast: number[];
    exactly: number[];
    noStars: number;
    flag: Record<FlagFilter, number>;
    type: Record<TypeFilter, number>;
    exported: number;
    hasFaces: number;
    people: Record<number, number>;
    markedBy: Record<MakerFilter, number>;
}

function typeOf(photo: Photo): TypeFilter {
    if (photo.IsVideo) return 'video';
    return photo.isRAW ? 'raw' : 'jpeg';
}

function isUnreviewed(path: string, facts: Facts): boolean {
    return !facts.picked.has(path) && !facts.rejected.has(path) && !facts.ratings[path] && !facts.exported.has(path);
}

function flagPasses(path: string, flag: FlagFilter, facts: Facts): boolean {
    switch (flag) {
    case 'any': return true;
    case 'picked': return facts.picked.has(path);
    case 'rejected': return facts.rejected.has(path);
    case 'unreviewed': return isUnreviewed(path, facts);
    }
}

function starsPass(stars: number, filter: StarFilter): boolean {
    switch (filter.mode) {
    case 'any': return true;
    case 'none': return stars === 0;
    case 'atLeast': return stars >= filter.stars;
    case 'exactly': return stars === filter.stars;
    }
}

// The groups of chips that a photo does not pass.
function failed(photo: Photo, filters: Filters, facts: Facts, chosenPeople: ReadonlySet<string>, run: ReadonlySet<string>): Group[] {
    const path = photo.Path;
    const score = facts.scores[path];
    const result: Group[] = [];
    if (!starsPass(facts.ratings[path] || 0, filters.stars)) result.push('stars');
    if (!flagPasses(path, filters.flag, facts)) result.push('flag');
    // A pair is both a RAW and a JPEG.
    if (filters.type !== 'any' && typeOf(photo) !== filters.type && !(filters.type === 'raw' && facts.withRAW?.has(path))) result.push('type');
    if (filters.exported && !facts.exported.has(path)) result.push('exported');
    if (filters.hasFaces && !score?.faceCount) result.push('hasFaces');
    if (filters.people.length > 0 && !chosenPeople.has(path)) result.push('people');
    if (filters.minScore > 0 && !(score && score.score * 100 >= filters.minScore)) result.push('minScore');
    if (run.size > 0 && !inRun(path, run, facts)) result.push('run');
    if (filters.markedBy !== 'any' && !markedBy(path, filters.markedBy, facts)) result.push('markedBy');
    return result;
}

/** Reports whether a run worked on the photo, or on the RAW file it stands for. */
export function inRun(path: string, run: ReadonlySet<string>, facts: Pick<Facts, 'withRAW'>): boolean {
    const raw = facts.withRAW?.get(path);
    return run.has(path) || (typeof raw === 'string' && run.has(raw));
}

/**
 * Reports whether a mark that the photo shows is by that maker. Of a RAW and
 * JPEG shown as one photo, a reject of one file only and the lower stars are
 * not shown, so they don't count.
 */
function markedBy(path: string, maker: MakerFilter, facts: Facts): boolean {
    const shows = (file: string) => {
        const mark = facts.makers?.[file];
        if (!mark) return false;
        const flags = mark.flag === 'pick' ? facts.picked : facts.rejected;
        return (mark.flagBy === maker && flags.has(path)) || (mark.starsBy === maker && mark.stars === facts.ratings[path]);
    };
    const raw = facts.withRAW?.get(path);
    return shows(path) || (typeof raw === 'string' && shows(raw));
}

function emptyCounts(): Counts {
    return {
        atLeast: [0, 0, 0, 0, 0], exactly: [0, 0, 0, 0, 0], noStars: 0,
        flag: { any: 0, picked: 0, unreviewed: 0, rejected: 0 },
        type: { any: 0, raw: 0, jpeg: 0, video: 0 },
        exported: 0, hasFaces: 0, people: {},
        markedBy: { any: 0, person: 0, assistant: 0, connection: 0 },
    };
}

/** Reports whether the chips leave a photo. */
export function passes(photo: Photo, filters: Filters, facts: Facts): boolean {
    const chosen = new Set(facts.people.filter(c => filters.people.includes(c.id)).flatMap(c => c.photoPaths ?? []));
    return failed(photo, filters, facts, chosen, new Set(filters.run)).length === 0;
}

/** Names the chosen filters, to say what hides the photos. */
export function filterNames(filters: Filters, personLabel: (id: number) => string): string[] {
    const names: string[] = [];
    const { stars } = filters;
    if (stars.mode === 'none') names.push('no stars');
    else if (stars.mode !== 'any') names.push(`${stars.mode === 'atLeast' ? 'at least' : 'exactly'} ${stars.stars} ${stars.stars === 1 ? 'star' : 'stars'}`);
    if (filters.flag !== 'any') names.push(filters.flag);
    if (filters.type !== 'any') names.push({ raw: 'RAW', jpeg: 'JPEG', video: 'video' }[filters.type]);
    if (filters.exported) names.push('exported');
    if (filters.hasFaces) names.push('has faces');
    if (filters.people.length > 0) names.push(filters.people.map(personLabel).join(' or '));
    if (filters.minScore > 0) names.push(`AI score ${filters.minScore} or more`);
    if (filters.run.length > 0) names.push('from one AI run');
    if (filters.markedBy !== 'any') names.push(`marked by ${{ person: 'you', assistant: 'an assistant', connection: 'a connected program' }[filters.markedBy]}`);
    return names;
}

/**
 * Applies the chips and counts what each choice would leave, in one pass over
 * the photos. A photo counts for the choices of a chip if it passes all the
 * other chips. keep is shown even if it no longer passes: the current photo must
 * not vanish because it was just marked.
 */
export function applyFilters(photos: Photo[], filters: Filters, facts: Facts, keep = '') {
    const chosenPeople = new Set(facts.people.filter(c => filters.people.includes(c.id)).flatMap(c => c.photoPaths ?? []));
    const peopleOf = new Map<string, number[]>();
    for (const cluster of facts.people) {
        for (const path of new Set(cluster.photoPaths ?? [])) peopleOf.set(path, [...peopleOf.get(path) ?? [], cluster.id]);
    }
    const run = new Set(filters.run);
    const counts = emptyCounts();
    const shown: Photo[] = [];
    for (const photo of photos) {
        const path = photo.Path;
        const misses = failed(photo, filters, facts, chosenPeople, run);
        if (misses.length === 0 || path === keep) shown.push(photo);
        const countsFor = (group: Group) => misses.length === 0 || (misses.length === 1 && misses[0] === group);
        if (countsFor('stars')) {
            const stars = facts.ratings[path] || 0;
            if (stars === 0) counts.noStars++;
            else {
                counts.exactly[stars - 1]++;
                for (let i = 0; i < stars; i++) counts.atLeast[i]++;
            }
        }
        if (countsFor('flag')) {
            for (const flag of ['any', 'picked', 'unreviewed', 'rejected'] as const) {
                if (flagPasses(path, flag, facts)) counts.flag[flag]++;
            }
        }
        if (countsFor('type')) {
            counts.type.any++;
            counts.type[typeOf(photo)]++;
            if (typeOf(photo) !== 'raw' && facts.withRAW?.has(path)) counts.type.raw++;
        }
        if (countsFor('exported') && facts.exported.has(path)) counts.exported++;
        if (countsFor('hasFaces') && facts.scores[path]?.faceCount) counts.hasFaces++;
        if (countsFor('markedBy')) {
            counts.markedBy.any++;
            for (const maker of ['person', 'assistant', 'connection'] as const) {
                if (markedBy(path, maker, facts)) counts.markedBy[maker]++;
            }
        }
        if (countsFor('people')) {
            for (const id of peopleOf.get(path) ?? []) counts.people[id] = (counts.people[id] ?? 0) + 1;
        }
    }
    return { shown, counts };
}

// IMG_2 comes before IMG_10.
const byName = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

function fileName(path: string): string {
    return path.slice(Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1);
}

// The date of the file in the form of a capture time.
function fileTime(photo: Photo): string {
    return String(photo.TakenAt ?? '').slice(0, 19);
}

/** What the orders go by. */
export interface OrderFacts {
    ratings: Record<string, number>;
    scores: Scores;
    /**
     * Capture times, which sort as text. null while they are being read. A photo
     * without one goes by the date of its file.
     */
    takenAt: ReadonlyMap<string, string> | null;
}

/**
 * Returns the photos in the given order, without changing the list. Equal photos
 * follow the file name and then the path, so the order is always the same. While
 * capture times are being read the order is by name, so that photos don't move
 * under the pointer as the times come in.
 */
export function sortPhotos(photos: Photo[], order: Order, facts: OrderFacts): Photo[] {
    const names = (a: Photo, b: Photo) =>
        byName.compare(fileName(a.Path), fileName(b.Path)) || byName.compare(a.Path, b.Path);
    const primary: Record<Order, (a: Photo, b: Photo) => number> = {
        time: (a, b) => {
            const times = facts.takenAt;
            if (!times) return 0;
            const x = times.get(a.Path) ?? fileTime(a);
            const y = times.get(b.Path) ?? fileTime(b);
            return x < y ? -1 : x > y ? 1 : 0;
        },
        name: () => 0,
        stars: (a, b) => (facts.ratings[b.Path] || 0) - (facts.ratings[a.Path] || 0),
        score: (a, b) => (facts.scores[b.Path]?.score ?? 0) - (facts.scores[a.Path]?.score ?? 0),
    };
    return [...photos].sort((a, b) => primary[order](a, b) || names(a, b));
}
