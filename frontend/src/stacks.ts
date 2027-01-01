// Similar shots as one cell each. Pure, so that every rule is a row of a test table.

import type { model } from '../wailsjs/go/models';

/** A group of similar shots as the last search stored it. */
export interface SimilarShots {
    /** The files of each shot, and whether it is meant to stay. */
    shots: { paths: string[]; keep: boolean }[];
}

/** What a cell says about the stack it belongs to. */
export interface StackCell {
    /** Names the stack, for opening and closing it. */
    id: string;
    open: boolean;
    /** On the cell that opens and closes the stack: "6", or "3 of 6" while a filter hides some. */
    count?: string;
}

export interface Stacked {
    /** The photos to show, each stack at the place of its first one. */
    photos: model.Photo[];
    /** By the path of the shown photo. */
    cells: ReadonlyMap<string, StackCell>;
    /** The stack of every photo that is hidden in a closed one, by its path. */
    hidden: ReadonlyMap<string, string>;
}

const NONE = new Map<string, never>();

/**
 * Puts the photos of each group together. A closed stack shows one: a shot that
 * is meant to stay, or else the first. present is every photo of the folder, as
 * shown is what the filters let through of it, in order. A group with fewer than
 * two photos left in the folder is no stack.
 */
export function stackPhotos(
    shown: model.Photo[], present: model.Photo[], groups: SimilarShots[], open: ReadonlySet<string>,
): Stacked {
    if (groups.length === 0) return { photos: shown, cells: NONE, hidden: NONE };
    const inFolder = new Set(present.map(p => p.Path));
    const stackOf = new Map<string, { id: string; total: number; keep: boolean }>();
    for (const group of groups) {
        // A shot is there as whichever of its files is a photo of the folder.
        const members = group.shots.flatMap(shot => {
            const path = shot.paths.find(p => inFolder.has(p));
            return path === undefined ? [] : [{ path, keep: shot.keep }];
        });
        if (members.length < 2) continue;
        const id = group.shots[0].paths[0];
        for (const m of members) stackOf.set(m.path, { id, total: members.length, keep: m.keep });
    }
    const inStack = new Map<string, model.Photo[]>();
    for (const photo of shown) {
        const id = stackOf.get(photo.Path)?.id;
        if (id === undefined) continue;
        const members = inStack.get(id);
        if (members) members.push(photo);
        else inStack.set(id, [photo]);
    }

    const photos: model.Photo[] = [];
    const cells = new Map<string, StackCell>();
    const hidden = new Map<string, string>();
    const placed = new Set<string>();
    for (const photo of shown) {
        const stack = stackOf.get(photo.Path);
        if (!stack) {
            photos.push(photo);
            continue;
        }
        const { id, total } = stack;
        if (placed.has(id)) continue;
        placed.add(id);
        const members = inStack.get(id)!;
        const count = members.length === total ? `${total}` : `${members.length} of ${total}`;
        if (open.has(id)) {
            photos.push(...members);
            members.forEach((m, i) => cells.set(m.Path, { id, open: true, count: i === 0 ? count : undefined }));
            continue;
        }
        const cover = members.find(m => stackOf.get(m.Path)!.keep) ?? members[0];
        photos.push(cover);
        cells.set(cover.Path, { id, open: false, count });
        for (const m of members) if (m !== cover) hidden.set(m.Path, id);
    }
    return { photos, cells, hidden };
}
