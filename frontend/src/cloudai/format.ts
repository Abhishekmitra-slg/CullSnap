import type {app} from '../../wailsjs/go/models';

export const money = (usd: number) => `$${usd.toFixed(2)}`;

export function tokens(n: number): string {
    if (n >= 1e6) return `${(n / 1e6).toFixed(1)}M`;
    if (n >= 1e3) return `${Math.round(n / 1e3)}k`;
    return String(n);
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** "2026-12-31" as "31 Dec 2026". */
export function day(date: string): string {
    const [year, month, dayOfMonth] = date.split('-').map(Number);
    return year && month && dayOfMonth ? `${dayOfMonth} ${MONTHS[month - 1]} ${year}` : date;
}

/** What a provider has used this month, against its budget. */
export function monthUse(p: app.AIProviderInfo): string {
    if (p.local) return `${tokens(p.spentTokens)} tokens this month · no cost`;
    if (p.priceIn === '') {
        return p.limitTokens > 0
            ? `${tokens(p.spentTokens)} of ${tokens(p.limitTokens)} tokens this month`
            : `${tokens(p.spentTokens)} tokens this month · no monthly budget`;
    }
    return p.limitUSD > 0
        ? `${money(p.spentUSD)} of ${money(p.limitUSD)} this month`
        : `${money(p.spentUSD)} this month · no monthly budget`;
}

// The figures of a run sheet. A limit is never shown smaller than it is.
export const floorCents = (usd: number) => Math.floor(usd * 100 + 1e-6) / 100;
export const ceilCents = (usd: number) => Math.ceil(usd * 100 - 1e-6) / 100;
export const capDollars = (usd: number) => money(ceilCents(usd));
export const aboutDollars = (usd: number) => usd > 0 && usd < 0.005 ? 'less than $0.01' : money(usd);

export function tokenWords(n: number): string {
    if (n >= 1e6) return `${(n / 1e6).toFixed(1)} million`;
    return (n >= 1e4 ? Math.round(n / 1000) * 1000 : n).toLocaleString('en-US');
}
