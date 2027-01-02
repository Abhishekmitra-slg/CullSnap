// What a suggestion is to the window, apart from React, so that every rule is a
// row of a test table (design-agents.md 10.1 and 13.2, point 5).
import type {MarkChange, Proposal, ProposalRow} from '../backend';
import type {ProposalEvent} from '../assistant/types';
import type {FileChange} from '../history';

/** A row with the proposal it belongs to. */
export interface Row extends ProposalRow {
    run: number;
    /** Who suggested it. */
    by: string;
}

export type RowState = 'suggested' | 'accepted' | 'left';

/** The choices as the backend stores them. */
export const STORED: Record<RowState, string> = {suggested: '', accepted: 'accepted', left: 'left_out'};

/** Whether anything of the row is still to be decided. */
export const waiting = (row: ProposalRow) => row.state === 'open' && row.status !== 'done' && row.status !== 'gone';

export function rowsOf(proposal: Proposal): Row[] {
    return proposal.rows.filter(waiting).map(row => ({...row, run: proposal.run, by: proposal.by || 'The assistant'}));
}

/** A proposal with something left to decide, as its card shows it. */
export function summaryOf(proposal: Proposal): (ProposalEvent & {by: string}) | null {
    const rows = rowsOf(proposal);
    if (rows.length === 0) return null;
    // A row marked otherwise since is counted as that and by nothing it would do.
    const would = rows.filter(r => r.status !== 'changed');
    const count = (test: (r: Row) => boolean) => would.filter(test).length;
    return {
        turn: 0, run: proposal.run, by: rows[0].by, state: 'open',
        picks: count(r => r.setFlag && r.flagTo === 'pick'),
        rejects: count(r => r.setFlag && r.flagTo === 'reject'),
        ratings: count(r => r.setStars),
        yours: count(r => r.status === 'yours'),
        changed: rows.length - would.length,
    };
}

/** What the row stands as: rows that fit start as accepted, the others wait for a yes. */
export function stateOf(row: ProposalRow): RowState {
    if (row.choice === STORED.accepted) return 'accepted';
    if (row.choice === STORED.left) return 'left';
    return row.status === 'fits' ? 'accepted' : 'suggested';
}

const starWords = (n: number) => (n === 1 ? '1 star' : `${n} stars`);

/** What the row suggests, in words. */
export function suggested(row: Pick<ProposalRow, 'setFlag' | 'flagTo' | 'setStars' | 'starsTo'>): string {
    const parts: string[] = [];
    if (row.setFlag) parts.push(row.flagTo === 'none' ? 'no pick or reject' : row.flagTo);
    if (row.setStars) parts.push(row.starsTo === 0 ? 'no stars' : starWords(row.starsTo));
    return parts.join(' and ');
}

/** The same with its article, for a sentence: "a pick and 4 stars". */
export function suggestedPhrase(row: Pick<ProposalRow, 'setFlag' | 'flagTo' | 'setStars' | 'starsTo'>): string {
    const words = suggested(row);
    return row.setFlag && row.flagTo !== 'none' ? `a ${words}` : words;
}

/** Why a row does not start as accepted, or '' if it does. */
export function caution(row: ProposalRow): string {
    if (row.status === 'changed') return 'You have marked it otherwise since';
    if (row.status !== 'yours') return '';
    if (row.setFlag && row.flag !== 'none') return `You marked this as a ${row.flag}`;
    return `You gave this ${starWords(row.stars)}`;
}

/** The mark of a suggestion on a cell of the grid. */
export interface CellSuggestion {
    state: 'suggested' | 'accepted';
    /** What is suggested, if all suggestions about the photo agree. */
    flag?: string;
    stars?: number;
    /** How many suggestions there are that differ from one another. */
    differ?: number;
    by: string;
}

/**
 * The mark of one shown photo, from the rows of its files. In a review only the
 * reviewed run counts, and a row that is left out has no mark.
 */
export function cellOf(rows: readonly Row[], reviewing: number | null): CellSuggestion | undefined {
    const shown = reviewing === null ? rows : rows.filter(r => r.run === reviewing && stateOf(r) !== 'left');
    if (shown.length === 0) return undefined;
    const first = shown[0];
    const runs = new Set(shown.map(r => r.run));
    // Two files of one pair in one run count as one suggestion.
    if (new Set(shown.map(suggested)).size > 1 && runs.size > 1) return {state: 'suggested', differ: runs.size, by: first.by};
    const flagRow = shown.find(r => r.setFlag);
    const starsRow = shown.find(r => r.setStars);
    return {
        state: reviewing !== null && shown.every(r => stateOf(r) === 'accepted') ? 'accepted' : 'suggested',
        flag: flagRow?.flagTo,
        stars: starsRow?.starsTo,
        by: first.by,
    };
}

/** What a screen reader hears for it. */
export function cellWords(s: CellSuggestion): string {
    if (s.differ) return `${s.differ} suggestions that differ`;
    const what = suggested({setFlag: s.flag !== undefined, flagTo: s.flag ?? '', setStars: s.stars !== undefined, starsTo: s.stars ?? 0});
    return `suggested ${what} by ${s.by}, ${s.state === 'accepted' ? 'accepted, ' : ''}not yet applied`;
}

/** The changes that apply rows, each from the marks the file has now. */
export function changesOf(rows: readonly Row[]): MarkChange[] {
    return rows.map(r => ({
        path: r.path,
        setFlag: r.setFlag, flagFrom: r.setFlag ? r.flag : 'none', flagTo: r.setFlag ? r.flagTo : 'none',
        setStars: r.setStars, starsFrom: r.setStars ? r.stars : 0, starsTo: r.setStars ? r.starsTo : 0,
        proposal: r.run,
    }));
}

/** The same as a step of the history. */
export function stepOf(changes: readonly MarkChange[]): FileChange[] {
    return changes.map(c => ({
        path: c.path,
        ...(c.setFlag && {flag: {from: c.flagFrom as 'pick', to: c.flagTo as 'pick'}}),
        ...(c.setStars && {stars: {from: c.starsFrom, to: c.starsTo}}),
    }));
}
