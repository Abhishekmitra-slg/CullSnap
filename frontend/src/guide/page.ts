// What a page of the guide is. Node reads these files without a build step, for
// scripts/guide.ts, so they import each other with the ".ts" and hold no JSX.

/** The groups of the list, in the order of the work. */
export const GROUPS = ['Start', 'Add photos', 'Cull', 'AI', 'Export', 'CullSnap'] as const;
export type Group = (typeof GROUPS)[number];

/** The systems that CullSnap runs on, as the backend names them. */
export type System = 'darwin' | 'windows' | 'linux';

/** One page of the guide, and the parts of CullSnap that it explains. */
export interface Page {
    id: string;
    group: Group;
    title: string;
    /** What the page is for, in one sentence. */
    summary: string;
    /** More words that find it, such as what other programs call it. */
    words?: string;
    /**
     * The text, as text.ts reads it. **Name** is a name on the screen and has to
     * be one that the page's sources show. [key:id], [setting:id] and [page:id]
     * are written out from the lists of commands, settings and pages.
     */
    text: string;
    /** Said on top of the page on a system where the feature is missing or differs. */
    onSystem?: Partial<Record<System, string>>;

    // What the page explains. scripts/guide.ts fails for anything in no page.
    /** Ids of commands. "photo.stars.*" stands for all that start so. */
    commands?: readonly string[];
    settings?: readonly string[];
    /** Methods of the backend that the window calls. */
    methods?: readonly string[];
    /** Files of src, or folders with "/" at the end. When their visible words change, the page has to be looked at. */
    sources?: readonly string[];
}
