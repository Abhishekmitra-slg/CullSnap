import { useMemo } from 'react';
import type { model } from '../../wailsjs/go/models';
import { filesOf, pairMarks, pairShots } from '../shots';
import type { Marks } from './useMarks';

const NONE: ReadonlyMap<string, string> = new Map();

/**
 * Shows a RAW and its JPEG or HEIC as one photo, if that is switched on: which
 * files are hidden, the marks as the shown photos carry them, and marking that
 * writes to both files.
 */
export function usePairs(on: boolean, files: model.Photo[], marks: Marks) {
    const raws = useMemo(() => on ? pairShots(files).raws : NONE, [on, files]);
    // The shown photo of each hidden file.
    const hidden = useMemo(() => new Map([...raws].map(([shownPath, raw]) => [raw, shownPath])), [raws]);
    const { picked, rejected, exported, ratings } = marks;
    const shown = useMemo(
        () => pairMarks({ picked, rejected, exported, ratings }, raws), [picked, rejected, exported, ratings, raws]);
    // Rejected files of a photo that is not shown as rejected: a move leaves them.
    const halfRejected = useMemo(() => [...raws].flatMap(([shownPath, raw]) =>
        rejected.has(shownPath) === rejected.has(raw) ? [] : [rejected.has(raw) ? raw : shownPath]), [raws, rejected]);
    // The stars of a pair whose two files disagree, as after a change to one .xmp
    // file by another program. The photo shows the higher ones and says so.
    const starNotes = useMemo(() => new Map([...raws].flatMap(([shownPath, raw]) => {
        const own = ratings[shownPath] || 0;
        const other = ratings[raw] || 0;
        if (own === other) return [];
        const ending = (path: string) => path.slice(path.lastIndexOf('.') + 1).toUpperCase();
        return [[shownPath, `Stars differ: ${ending(shownPath)} ${own}, ${ending(raw)} ${other}`] as const];
    })), [raws, ratings]);
    const one = useMemo(
        () => (photos: model.Photo[]) => hidden.size === 0 ? photos : photos.filter(p => !hidden.has(p.Path)),
        [hidden]);

    // Two files of one photo can carry different marks from before they were shown
    // as one. The marks then toggle by what is on screen.
    const differ = (paths: string[], value: (path: string) => unknown) => paths.some(path => {
        const raw = raws.get(path);
        return raw !== undefined && value(path) !== value(raw);
    });

    return {
        raws,
        halfRejected,
        starNotes,
        marks: shown,
        /** The list without the files that are shown as part of another. */
        one,
        togglePick: (paths: string[]) => {
            const all = paths.every(path => shown.picked.has(path));
            if (all && differ(paths, path => picked.has(path))) void marks.setFlag(filesOf(paths, raws), 'none');
            else void marks.togglePick(filesOf(paths, raws));
        },
        reject: (paths: string[]) => void marks.setFlag(filesOf(paths, raws), 'reject'),
        unflag: (paths: string[]) => void marks.setFlag(filesOf(paths, raws), 'none'),
        rate: (paths: string[], stars: number) => {
            const all = paths.every(path => shown.ratings[path] === stars);
            if (!all || !differ(paths, path => ratings[path] || 0)) void marks.rate(filesOf(paths, raws), stars);
            // Both files have stars of their own: the key settles which count.
            else if (filesOf(paths, raws).every(path => ratings[path])) void marks.setRating(filesOf(paths, raws), stars);
            else void marks.setRating(filesOf(paths, raws), 0);
        },
        setRating: (paths: string[], stars: number) => void marks.setRating(filesOf(paths, raws), stars),
        /**
         * The files that "export the picks" takes from a list of all files. A picked
         * pair is its JPEG or HEIC, and the export sheet says whether the RAW goes
         * along. A RAW that alone was picked was meant, so it is taken too.
         */
        picks: (all: model.Photo[]) => all.filter(p => {
            const partner = hidden.get(p.Path);
            return partner === undefined ? shown.picked.has(p.Path) : picked.has(p.Path) && !picked.has(partner);
        }),
    };
}
