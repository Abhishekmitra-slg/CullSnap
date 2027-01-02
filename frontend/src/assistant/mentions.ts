// Photos named in a question: "@" lists the folder's photos, and a file name
// typed in full counts too. A name that several photos have means all of them,
// unless one was taken from the list.

export interface NamedPhoto {
    name: string;
    path: string;
}

const MAX_MATCHES = 8;
const MAX_MENTIONED = 500;
const NAME_CHARACTER = /[\p{L}\p{N}_-]/u;

/** The "@..." that the caret stands at the end of, or null. */
export function mentionAt(text: string, caret: number): {start: number; query: string} | null {
    const found = /(^|\s)@([^\s@]*)$/.exec(text.slice(0, caret));
    if (!found) return null;
    const query = found[2];
    return {start: caret - query.length - 1, query};
}

/** The photos whose names hold the query, those that begin with it first. */
export function matching(photos: readonly NamedPhoto[], query: string): NamedPhoto[] {
    const wanted = query.toLowerCase();
    const first: NamedPhoto[] = [];
    const rest: NamedPhoto[] = [];
    for (const photo of photos) {
        const at = photo.name.toLowerCase().indexOf(wanted);
        if (at === 0) first.push(photo);
        else if (at > 0 && rest.length < MAX_MATCHES) rest.push(photo);
        if (first.length === MAX_MATCHES) break;
    }
    return [...first, ...rest].slice(0, MAX_MATCHES);
}

function stands(text: string, name: string): boolean {
    for (let at = text.indexOf(name); at >= 0; at = text.indexOf(name, at + 1)) {
        const before = text[at - 1] ?? '';
        const after = text.slice(at + name.length, at + name.length + 2);
        // A dot and more after it is a longer name, such as "a.jpg.xmp".
        if (!NAME_CHARACTER.test(before) && !NAME_CHARACTER.test(after[0] ?? '') &&
            !(after[0] === '.' && NAME_CHARACTER.test(after[1] ?? ''))) return true;
    }
    return false;
}

/** The paths of the photos that the text names. chosen holds the ones taken
 * from the list, which also tells apart two photos of one name. */
export function mentionedPhotos(text: string, photos: readonly NamedPhoto[], chosen: ReadonlyMap<string, string>): string[] {
    const paths = new Map<string, string[]>();
    for (const {name, path} of photos) paths.set(name, [...paths.get(name) ?? [], path]);
    for (const [name, path] of chosen) paths.set(name, [path]);
    const out: string[] = [];
    for (const [name, of] of paths) {
        if (text.includes(name) && stands(text, name)) out.push(...of);
    }
    // A name is kept from the assistant only for a photo in this list.
    return out.slice(0, MAX_MENTIONED);
}
