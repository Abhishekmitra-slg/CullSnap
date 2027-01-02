// Who asked for the dialog that is about to open. A request of an assistant
// opens the usual dialog, which has to say that it was not the person's idea.
// The dialog may take long to come, as a big folder on a slow drive is counted
// first, so the note waits for it. It is dropped as soon as the person clicks or
// types something else: a dialog they open themselves can't wear it.

const INPUT = ['pointerdown', 'keydown'] as const;

let asker = '';

/** Forgets the note: a dialog has taken it, or the person is doing something else. */
export function askerTaken(): void {
    asker = '';
    for (const type of INPUT) window.removeEventListener(type, askerTaken, true);
}

/** Notes that the next dialog opens at the request of this caller. */
export function openingFor(name: string): void {
    asker = name;
    // The input that led here is already being handled, so these see the next one.
    for (const type of INPUT) window.addEventListener(type, askerTaken, true);
}

/** The caller that a dialog opening now was asked for by, or ''. */
export function askerNow(): string {
    return asker;
}
