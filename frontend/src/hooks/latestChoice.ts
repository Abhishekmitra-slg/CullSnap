// Looking for a recent folder can take seconds, and whatever the person chooses in
// that time must win. Every choice of a folder is counted here.
let latest = 0;

/** Takes note of a choice of a folder. Returns whether it is still the newest one. */
export function newChoice(): () => boolean {
    const mine = ++latest;
    return () => mine === latest;
}
