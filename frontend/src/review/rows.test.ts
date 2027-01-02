import {describe, expect, it} from 'vitest';
import type {ProposalRow} from '../backend';
import {caution, cellOf, cellWords, changesOf, rowsOf, stateOf, stepOf, suggested, suggestedPhrase, summaryOf, waiting, type Row} from './rows';

const row = (changes: Partial<Row> = {}): Row => ({
    path: '/s/a.jpg', setFlag: true, flagTo: 'pick', setStars: false, starsTo: 0, flag: 'none', stars: 0,
    reason: '', choice: '', state: 'open', status: 'fits', run: 7, by: 'Codex', ...changes,
});

describe('the rows of a proposal', () => {
    it.each<[string, Partial<ProposalRow>, boolean]>([
        ['one that fits', {}, true],
        ['one that would change a mark', {status: 'yours'}, true],
        ['one marked so already', {status: 'done'}, false],
        ['one whose file is gone', {status: 'gone'}, false],
        ['one that was applied', {state: 'applied'}, false],
    ])('has %s waiting: %o', (_name, changes, want) => {
        expect(waiting(row(changes))).toBe(want);
    });

    it.each<[Partial<Row>, string]>([
        [{}, 'accepted'],
        [{status: 'yours'}, 'suggested'],
        [{status: 'changed'}, 'suggested'],
        [{status: 'yours', choice: 'accepted'}, 'accepted'],
        [{choice: 'left_out'}, 'left'],
    ])('stands %o as %s', (changes, want) => {
        expect(stateOf(row(changes))).toBe(want);
    });

    it.each<[Partial<Row>, string]>([
        [{}, ''],
        [{status: 'yours', flag: 'reject'}, 'You marked this as a reject'],
        [{status: 'yours', setFlag: false, setStars: true, stars: 3}, 'You gave this 3 stars'],
        [{status: 'changed'}, 'You have marked it otherwise since'],
    ])('cautions about %o', (changes, want) => {
        expect(caution(row(changes))).toBe(want);
    });

    it('says what is suggested', () => {
        expect(suggested(row({setStars: true, starsTo: 1}))).toBe('pick and 1 star');
        expect(suggested(row({flagTo: 'none'}))).toBe('no pick or reject');
        expect(suggested(row({setFlag: false, setStars: true, starsTo: 0}))).toBe('no stars');
    });

    it('gives a flag its article in a sentence', () => {
        expect(suggestedPhrase(row({flagTo: 'reject'}))).toBe('a reject');
        expect(suggestedPhrase(row({setStars: true, starsTo: 4}))).toBe('a pick and 4 stars');
        expect(suggestedPhrase(row({setFlag: false, setStars: true, starsTo: 4}))).toBe('4 stars');
    });

    it('sums up what waits for a card, and nothing when nothing does', () => {
        const rows = [row(), row({path: '/s/b.jpg', flagTo: 'reject', status: 'yours'}), row({path: '/s/c.jpg', status: 'changed'})];
        expect(summaryOf({run: 7, by: 'Codex', rows} as never)).toMatchObject({picks: 1, rejects: 1, yours: 1, changed: 1, by: 'Codex'});
        expect(summaryOf({run: 7, by: '', rows: [row({state: 'applied'})]} as never)).toBeNull();
        expect(rowsOf({run: 7, by: '', rows: [row()]} as never)[0].by).toBe('The assistant');
    });
});

describe('the mark of a cell', () => {
    it('is one where the suggestions agree', () => {
        const cell = cellOf([row(), row({run: 8, by: 'Gemini CLI'})], null);
        expect(cell).toMatchObject({state: 'suggested', flag: 'pick'});
        expect(cellWords(cell!)).toBe('suggested pick by Codex, not yet applied');
    });

    it('is a count where they differ', () => {
        const cell = cellOf([row(), row({run: 8, flagTo: 'reject'})], null);
        expect(cell).toMatchObject({differ: 2});
        expect(cellWords(cell!)).toBe('2 suggestions that differ');
    });

    it('is of the reviewed run alone in a review, and says when it is accepted', () => {
        const cell = cellOf([row(), row({run: 8, flagTo: 'reject'})], 7);
        expect(cell).toMatchObject({state: 'accepted', flag: 'pick'});
        expect(cellWords(cell!)).toContain('accepted, not yet applied');
        expect(cellOf([row({choice: 'left_out'})], 7)).toBeUndefined();
    });
});

it('applies each row from the marks the file has now', () => {
    const changes = changesOf([row({flag: 'reject'}), row({path: '/s/b.jpg', setFlag: false, setStars: true, stars: 1, starsTo: 4})]);
    expect(changes).toEqual([
        {path: '/s/a.jpg', setFlag: true, flagFrom: 'reject', flagTo: 'pick', setStars: false, starsFrom: 0, starsTo: 0, proposal: 7},
        {path: '/s/b.jpg', setFlag: false, flagFrom: 'none', flagTo: 'none', setStars: true, starsFrom: 1, starsTo: 4, proposal: 7},
    ]);
    expect(stepOf(changes)).toEqual([
        {path: '/s/a.jpg', flag: {from: 'reject', to: 'pick'}},
        {path: '/s/b.jpg', stars: {from: 1, to: 4}},
    ]);
});
