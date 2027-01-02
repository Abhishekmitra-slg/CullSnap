// Who asked for the dialog that is about to open. A request of an assistant
// opens the usual dialog, which has to say that it was not the person's idea.
// The note lasts a few seconds only, so that it can't end up on a dialog that the
// person opens later, if the asked one never came.

const LASTS = 5000;

let asked: { name: string; at: number } | null = null;

/** Notes that the next dialog opens at the request of this caller. */
export function openingFor(name: string): void {
    asked = { name, at: Date.now() };
}

/** The caller that a dialog opening now was asked for by, or ''. */
export function askerNow(): string {
    return asked && Date.now() - asked.at < LASTS ? asked.name : '';
}

/** Forgets the note, once a dialog has taken it. */
export function askerTaken(): void {
    asked = null;
}
