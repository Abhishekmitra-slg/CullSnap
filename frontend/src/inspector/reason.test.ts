import { describe, expect, it } from 'vitest';
import { faults, firstSentence, GOOD, reasonFor, strengths, WEAK, type Parts } from './reason';

const none: Parts = { aesthetic: 0, composition: 0, sharpness: 0, face: 0, faces: 0, description: '' };
const just = (parts: Partial<Parts>) => reasonFor({ ...none, ...parts });

describe('firstSentence', () => {
    it.each([
        ['One. Two.', 'One.', 'Two.'],
        ['No full stop', 'No full stop', ''],
        ['An f/2.8 shot! Nice.', 'An f/2.8 shot!', 'Nice.'],
        ['Line one.\nLine two.', 'Line one.', 'Line two.'],
        ['', '', ''],
    ])('splits %j', (text, first, rest) => {
        expect(firstSentence(text)).toEqual([first, rest]);
    });
});

describe('reasonFor', () => {
    it('takes what the model wrote first', () => {
        expect(just({ description: 'A boat. It is dark.', sharpness: 0.9 })).toBe('A boat.');
    });

    // Every phrase of the table, at its limit.
    it.each([
        [{ sharpness: GOOD }, 'Sharp.'],
        [{ composition: GOOD }, 'Well composed.'],
        [{ aesthetic: GOOD }, 'Good looking.'],
        [{ sharpness: WEAK - 0.01 }, 'Not very sharp.'],
        [{ composition: WEAK - 0.01 }, 'The composition is weak.'],
        [{ aesthetic: WEAK - 0.01 }, 'The look scores low.'],
        [{ faces: 1, face: WEAK - 0.01 }, 'The face is soft.'],
        [{ faces: 3, face: WEAK - 0.01 }, 'No face is sharp.'],
    ])('says %j as %j', (parts, sentence) => {
        expect(just(parts)).toBe(sentence);
    });

    it('tests every phrase of the table', () => {
        expect(strengths).toHaveLength(3);
        expect(faults).toHaveLength(4);
    });

    it('joins several', () => {
        expect(just({ sharpness: 0.9, composition: 0.9, faces: 1, face: 0.1 })).toBe('Sharp and well composed. The face is soft.');
    });

    it.each([
        ['nothing measured', {}],
        ['all in between', { sharpness: WEAK, composition: 0.7, aesthetic: GOOD - 0.01 }],
        ['a face that was not measured', { faces: 1 }],
        ['face sharpness without a face', { face: 0.1 }],
    ])('claims nothing for %s', (_, parts) => {
        expect(just(parts)).toBe('Nothing stands out.');
    });
});
