/**
 * The page of the guide for what is on the screen, or undefined for the main
 * view. Dialogs and views name theirs with data-guide. A dialog is later in the
 * page than what it covers, and one without a page leaves it to that.
 */
export const pageInFront = (): string | undefined =>
    [...document.querySelectorAll<HTMLElement>('[data-guide]')].at(-1)?.dataset.guide;
