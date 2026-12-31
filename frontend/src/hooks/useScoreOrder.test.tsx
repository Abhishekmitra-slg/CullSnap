import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import type { Scores } from '../filters/filtering';
import { useScoreOrder } from './useScoreOrder';

afterEach(cleanup);

const scored = (score: number): Scores => ({ a: { score, faceCount: 0 } });

it('holds the scores of a folder once they are loaded, and never those of another', () => {
    const { result, rerender } = renderHook(
        ([dir, loaded, scores, frozen]: [string, string, Scores, boolean]) => useScoreOrder(dir, loaded, scores, frozen),
        { initialProps: ['/b', '/b', scored(1), false] },
    );
    // Back to the folder under analysis, with the other folder's scores still there.
    rerender(['/a', '/b', scored(1), true]);
    rerender(['/a', '', {}, true]);
    expect(result.current).toEqual({});

    rerender(['/a', '/a', scored(2), true]);
    rerender(['/a', '/a', scored(3), true]);
    expect(result.current).toEqual(scored(2));

    rerender(['/a', '/a', scored(3), false]);
    expect(result.current).toEqual(scored(3));
});
