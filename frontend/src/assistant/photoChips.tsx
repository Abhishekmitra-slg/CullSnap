// The photos that an assistant names by its ids ("p12"), shown as chips: a
// thumbnail and the file name. Only an id that the backend gave out becomes one,
// so other text that looks like an id stays as it is.
import {createContext, Fragment, useContext, type ReactNode} from 'react';
import styles from './assistant.module.css';

export interface PhotoChip {
    name: string;
    thumbnail: string;
    onPick: () => void;
}

/** The chip of an id, or undefined for one that names no photo. */
export const PhotoChips = createContext<(id: string) => PhotoChip | undefined>(() => undefined);

// An id stands alone: "p12" in "IMG_p12.jpg" is part of a name. The character
// before is matched as a group, because a lookbehind stops the whole window from
// loading on macOS 12.
const ID = /(^|[^\p{L}\p{N}_./-])(p[1-9]\d{0,6})(?![\p{L}\p{N}_/-]|\.[\p{L}\p{N}])/gu;

/** The text cut at its ids: plain text at the even places, ids at the odd ones. */
function pieces(text: string): string[] {
    const out: string[] = [];
    let end = 0;
    for (const found of text.matchAll(ID)) {
        const start = found.index + found[1].length;
        out.push(text.slice(end, start), found[2]);
        end = start + found[2].length;
    }
    out.push(text.slice(end));
    return out;
}

/** The ids that a text may name. */
export function photoIDs(text: string): string[] {
    return pieces(text).filter((_, i) => i % 2 === 1);
}

export function WithPhotos({text}: {text: string}): ReactNode {
    const chipOf = useContext(PhotoChips);
    return pieces(text).map((part, i) => {
        const chip = i % 2 === 1 ? chipOf(part) : undefined;
        if (!chip) return <Fragment key={i}>{part}</Fragment>;
        return (
            // A press must not move the focus from the field or the grid.
            <button key={i} type="button" className={styles.chip} onMouseDown={e => e.preventDefault()} onClick={chip.onPick}>
                <img src={chip.thumbnail} alt="" />{chip.name}
            </button>
        );
    });
}
