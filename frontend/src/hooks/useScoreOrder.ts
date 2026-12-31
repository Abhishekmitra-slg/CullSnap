import { useState } from 'react';
import type { Scores } from '../photoFilters';

/**
 * The scores to order by. While frozen, they are the ones the folder had then,
 * so that photos don't jump about under the pointer as new scores arrive.
 * loadedDir is the folder whose saved scores are there: until it is this one,
 * nothing is held on to.
 */
export function useScoreOrder(dir: string, loadedDir: string, scores: Scores, frozen: boolean): Scores {
    const [held, setHeld] = useState<{ dir: string; scores: Scores } | null>(null);
    // Set during the render, so that the order never jumps for one frame.
    if (frozen && loadedDir === dir && held?.dir !== dir) setHeld({ dir, scores });
    if (!frozen && held) setHeld(null);
    return frozen && held?.dir === dir ? held.scores : scores;
}
