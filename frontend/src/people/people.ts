/** A person as the sidebar and the People view show them. */
export interface Person {
    id: number;
    label: string;
    /** Number of photos. */
    count: number;
    /** A whole photo of the person, for when there is no picture of the face. */
    thumbnail: string;
}

/** Reports whether the analysis chose the name, as opposed to the user. */
export const isAutoNamed = (label: string) => /^Person \d+$/.test(label);

/** Named people first, then those with the most photos. */
export function sortPeople<T extends { label: string; count: number }>(people: T[]): T[] {
    return [...people].sort((a, b) =>
        Number(isAutoNamed(a.label)) - Number(isAutoNamed(b.label)) || b.count - a.count);
}

/** A ref for what takes the focus when it appears because the person asked for it. */
export const takeFocus = (element: HTMLElement | null) => element?.focus();
