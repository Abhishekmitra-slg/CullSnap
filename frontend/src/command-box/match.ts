/** Something that can be searched for. */
export interface Searchable {
    label: string;
    /** More words that find it. */
    words?: string;
}

/** A thing to search with its text ready, so that typing does not prepare it again. */
export interface Prepared<T> {
    item: T;
    text: string;
}

// Some drives and Macs store a name with its accents apart from the letters, and
// what is typed has them joined.
const plain = (text: string) => text.normalize('NFC').toLowerCase();

export function prepare<T extends Searchable>(items: readonly T[]): Prepared<T>[] {
    return items.map(item => ({ item, text: plain(` ${item.label} ${item.words ?? ''}`) }));
}

/**
 * The things that hold every typed word, at most limit of them. Those where the
 * words start a word come first, and apart from that the order stays.
 */
export function match<T>(items: readonly Prepared<T>[], query: string, limit: number): T[] {
    const words = plain(query).split(/\s+/).filter(Boolean);
    const starts = words.map(word => ` ${word}`);
    const first: T[] = [];
    const rest: T[] = [];
    for (const { item, text } of items) {
        if (!words.every(word => text.includes(word))) continue;
        // File names are split by signs too: "0042" starts a word of "img_0042".
        if (starts.every((start, i) => text.includes(start) || text.includes(`_${words[i]}`) || text.includes(`-${words[i]}`))) {
            first.push(item);
            if (first.length === limit) break;
        } else if (rest.length < limit) rest.push(item);
    }
    return first.concat(rest).slice(0, limit);
}
