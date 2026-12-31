import { useState } from 'react';

/**
 * What an order goes by: scores or ratings. While frozen, they are the ones the
 * folder had then, so that photos don't jump about under the pointer as new ones
 * arrive. loadedDir is the folder whose saved values are there: until it is this
 * one, nothing is held on to.
 */
export function useScoreOrder<T>(dir: string, loadedDir: string, values: T, frozen: boolean): T {
    const [held, setHeld] = useState<{ dir: string; values: T } | null>(null);
    // Set during the render, so that the order never jumps for one frame.
    if (frozen && loadedDir === dir && held?.dir !== dir) setHeld({ dir, values });
    if (!frozen && held) setHeld(null);
    return frozen && held?.dir === dir ? held.values : values;
}
