// Which files of the list are one photo: a RAW and the JPEG or HEIC that the
// camera wrote beside it. Pure, so that every rule is a row of a test table.
// The backend's index for assistants follows the same rules (internal/shoot), with
// the same table of cases. Moves and exports keep more files together (internal/shots).

import type {Photo} from './backend';

/** The list with each pair as one photo. */
export interface Pairs {
    /** The photos to show: a pair is there as its JPEG or HEIC. */
    photos: Photo[];
    /** The RAW of each shown photo that has one, by the shown photo's path. */
    raws: ReadonlyMap<string, string>;
}

const RAW = /^(cr2|cr3|arw|nef|dng|raf|rw2|orf|nrw|pef|srw)$/;
const JPEG = /^(jpe?g)$/;
const HEIC = /^(heic|heif)$/;

// The path without its ending, and the ending. The case of the file's name does not
// count, but that of its folders does: on some disks Trip and trip are two folders.
function split(path: string): [string, string] {
    const slash = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'));
    const dot = path.lastIndexOf('.');
    const end = dot > slash ? dot : path.length;
    const name = path.slice(0, slash + 1) + path.slice(slash + 1, end).toLowerCase();
    return [name, path.slice(end + 1).toLowerCase()];
}

/**
 * Pairs one RAW with one JPEG, or else one HEIC, of the same name in the same
 * folder, whatever the case. With two RAW files or two JPEGs of a name, all stay
 * separate: there is no telling which belongs to which.
 */
export function pairShots(photos: Photo[]): Pairs {
    const named = new Map<string, { raws: string[]; jpegs: string[]; heics: string[] }>();
    for (const photo of photos) {
        const [name, ending] = split(photo.Path);
        let files = named.get(name);
        if (!files) named.set(name, files = { raws: [], jpegs: [], heics: [] });
        if (RAW.test(ending)) files.raws.push(photo.Path);
        else if (JPEG.test(ending)) files.jpegs.push(photo.Path);
        else if (HEIC.test(ending)) files.heics.push(photo.Path);
    }
    const raws = new Map<string, string>();
    for (const files of named.values()) {
        const shown = files.jpegs.length > 0 ? files.jpegs : files.heics;
        if (files.raws.length === 1 && shown.length === 1) raws.set(shown[0], files.raws[0]);
    }
    const hidden = new Set(raws.values());
    return { photos: hidden.size === 0 ? photos : photos.filter(p => !hidden.has(p.Path)), raws };
}

/** The photo that a file is shown as: of a pair's RAW, the JPEG or HEIC. */
export function shownAs(path: string, raws: ReadonlyMap<string, string>): string {
    for (const [shown, raw] of raws) if (raw === path) return shown;
    return path;
}

/** The marks of the files. */
export interface FileMarks {
    picked: Set<string>;
    rejected: Set<string>;
    exported: Set<string>;
    ratings: Record<string, number>;
}

/**
 * The marks as the shown photos carry them, without the hidden files, so that they
 * count photos. Older marks of a pair's two files can
 * differ: then it is picked or exported if one is, rejected only if both are, and
 * has the higher stars. The next mark makes the two the same.
 */
export function pairMarks(marks: FileMarks, raws: ReadonlyMap<string, string>): FileMarks {
    if (raws.size === 0) return marks;
    const picked = new Set(marks.picked);
    const rejected = new Set(marks.rejected);
    const exported = new Set(marks.exported);
    const ratings = { ...marks.ratings };
    for (const [shown, raw] of raws) {
        if (marks.picked.has(raw)) picked.add(shown);
        if (marks.exported.has(raw)) exported.add(shown);
        if (!marks.rejected.has(raw)) rejected.delete(shown);
        const stars = Math.max(ratings[shown] || 0, ratings[raw] || 0);
        if (stars > 0) ratings[shown] = stars;
        picked.delete(raw);
        exported.delete(raw);
        rejected.delete(raw);
        delete ratings[raw];
    }
    return { picked, rejected, exported, ratings };
}

/** The files that a mark on these photos has to be written to. */
export function filesOf(paths: string[], raws: ReadonlyMap<string, string>): string[] {
    return paths.flatMap(path => {
        const raw = raws.get(path);
        return raw ? [path, raw] : [path];
    });
}
