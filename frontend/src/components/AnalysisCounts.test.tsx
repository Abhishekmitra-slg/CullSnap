import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { AnalysisCounts } from './AnalysisCounts';

const text = (scored: number, faces: number, clusters: number, described: number, compared = 0) =>
    render(<AnalysisCounts summary={{ scored, faces, clusters, described, compared }} />).container.textContent;

describe('AnalysisCounts', () => {
    it.each([
        [2, 3, 1, 0, '2 photos analyzed, 3 faces found.1 person in this folder.'],
        [1, 0, 0, 1, '1 photo analyzed.1 photo described.'],
        // Continuing a run: the photos were analyzed before.
        [0, 0, 19, 4, '4 photos described.'],
        [0, 0, 19, 0, 'No new photos were analyzed.'],
    ])('says what a run with %i analyzed, %i faces, %i people and %i described did', (scored, faces, clusters, described, said) => {
        expect(text(scored, faces, clusters, described)).toBe(said);
    });

    it('says what a continued run that only compared photos did', () => {
        expect(text(0, 0, 19, 0, 2)).toBe('Photos of 2 people compared.');
    });
});
