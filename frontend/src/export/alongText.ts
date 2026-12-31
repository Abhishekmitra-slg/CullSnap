import type { model } from '../../wailsjs/go/models';

/** Says what came along with the picked photos, or undefined if nothing did. */
export function alongText(contents: model.ExportContents | undefined): string | undefined {
    if (!contents) return undefined;
    const kinds: Array<[number, string, string]> = [
        [contents.sidecars?.files ?? 0, '.xmp file', '.xmp files'],
        [contents.liveVideos?.files ?? 0, 'Live Photo video', 'Live Photo videos'],
        [contents.raws?.files ?? 0, 'RAW file', 'RAW files'],
    ];
    const parts = kinds.filter(([count]) => count > 0).map(([count, one, many]) => `${count} ${count === 1 ? one : many}`);
    if (parts.length === 0) return undefined;
    const last = parts.pop() as string;
    return `With ${parts.length > 0 ? `${parts.join(', ')} and ${last}` : last}.`;
}
