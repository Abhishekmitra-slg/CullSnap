// What the status line says about the use of AI, worked out from what the backend
// counts. Pure, so that every case can be tested without a window.
import type {AIBudget, AIUsage, AIUsageLine} from '../backend';
import {money, tokens} from '../cloudai/format';

/** From this share of a budget on, the item warns. */
export const WARN_AT = 0.8;

/** The figures, without "AI this month". Only the amount takes the warning colour. */
export interface UsageSummary {
    tokens: string;
    /** What it cost, or that a budget is used up; '' where there is no amount. */
    amount: string;
    warn: boolean;
}

export const summaryText = (s: UsageSummary) => [s.tokens, s.amount].filter(Boolean).join(' · ');

/** How full a budget is, by money or by tokens, whichever is fuller. */
export function budgetShare(b: AIBudget): number {
    return Math.max(
        b.limitUSD > 0 ? b.spentUSD / b.limitUSD : 0,
        b.limitTokens > 0 ? b.spentTokens / b.limitTokens : 0,
    );
}

const total = (lines: AIUsageLine[]) => lines.reduce((sum, line) => sum + line.totalTokens, 0);

/**
 * What to show, or null for nothing. Tokens of this computer are never added to
 * those of providers, or the amount would look like the price of all.
 */
export function summarize(usage: AIUsage | null, aiEnabled: boolean): UsageSummary | null {
    if (!usage) return null;
    const lines = usage.lines ?? [];
    const asked = (line: AIUsageLine) => line.kind === 'key' && (line.requests > 0 || line.totalTokens > 0);
    const paid = lines.filter(line => asked(line) && !line.free);
    const budgets = usage.budgets ?? [];

    if (paid.length === 0) {
        // A free program may run on another computer of the network, so the text
        // names no place once one was asked.
        const free = lines.filter(line => asked(line) && line.free);
        if (free.length > 0) {
            const all = total([...free, ...lines.filter(line => line.kind === 'local')]);
            return {tokens: `${tokens(all)} tokens · no cost`, amount: '', warn: false};
        }
        const local = lines.filter(line => line.kind === 'local');
        if (local.length > 0) return {tokens: `${tokens(total(local))} tokens · on this computer`, amount: '', warn: false};
        return aiEnabled ? {tokens: '0 tokens', amount: '', warn: false} : null;
    }

    const warn = budgets.some(b => budgetShare(b) >= WARN_AT);
    if (budgets.some(b => budgetShare(b) >= 1)) return {tokens: '', amount: 'Budget used up', warn: true};

    const used = `${tokens(total(paid))} tokens`;
    if (!paid.every(line => line.costKnown)) return {tokens: used, amount: '', warn};
    const cost = paid.reduce((sum, line) => sum + line.costUSD, 0);
    // "of $5.00" only where all of the amount counts against that one budget.
    const only = budgets.length === 1 && paid.every(line => line.sourceID === budgets[0].sourceID) ? budgets[0] : null;
    const of = only && only.limitUSD > 0 ? ` of ${money(only.limitUSD)}` : '';
    return {tokens: used, amount: `${money(cost)}${of}`, warn};
}

/** The figures of one row. A free or unpriced one has no amount. */
export function costText(line: AIUsageLine): string {
    if (line.kind === 'local' || line.free) return 'no cost';
    return line.costKnown ? money(line.costUSD) : 'price unknown';
}

/** The warnings that a change of the counts calls for. */
export function crossed(before: AIUsage, after: AIUsage): {source: string; usedUp: boolean}[] {
    const was = new Map((before.budgets ?? []).map(b => [b.sourceID, budgetShare(b)]));
    return (after.budgets ?? []).flatMap<{source: string; usedUp: boolean}>(b => {
        const old = was.get(b.sourceID);
        const now = budgetShare(b);
        if (old === undefined) return [];
        if (old < 1 && now >= 1) return [{source: b.source, usedUp: true}];
        return old < WARN_AT && now >= WARN_AT && now < 1 ? [{source: b.source, usedUp: false}] : [];
    });
}
