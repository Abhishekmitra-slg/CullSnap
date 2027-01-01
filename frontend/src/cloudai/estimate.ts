import {money} from './format';

// The only place with figures for what a photo takes: the picture at 1024 px with
// CullSnap's prompt, and the answer. The backend has no estimate for a model that is
// not yet in use; EstimateCloudRun needs a folder and the chosen provider, and works
// from that provider's own test. Its figure is kept here and shown wherever the same
// model appears.
export const INPUT_TOKENS = 1650;
export const OUTPUT_TOKENS = 250;
/** The output of a model that thinks first, the dearest case of a test request. */
const THINKING_TOKENS = 800;

/** A price in dollars per million tokens, as text, "" for unknown. */
export interface Prices {priceIn: string; priceOut: string}

const dollars = (p: Prices, input: number, output: number): number | null =>
    p.priceIn === '' || p.priceOut === '' ? null : (input * Number(p.priceIn) + output * Number(p.priceOut)) / 1e6;

export const costPerPhoto = (p: Prices) => dollars(p, INPUT_TOKENS, OUTPUT_TOKENS);

export const testCost = (p: Prices) => {
    // Models up to $5 per million out stay below a cent.
    const cost = dollars(p, INPUT_TOKENS, THINKING_TOKENS);
    return Number(p.priceOut) > 5 && cost !== null && cost >= 0.01 ? `Costs about ${money(cost)}.` : 'Costs less than a cent.';
};

/** A round number for "about": two figures that count. */
function about(n: number): string {
    if (n < 100) return String(Math.floor(n));
    const step = 10 ** (Math.floor(Math.log10(n)) - 1);
    return (Math.floor(n / step) * step).toLocaleString('en-US');
}

export const photosFor = (budget: number, perPhoto: number) => about(budget / perPhoto);

// The backend's cost of one photo, by provider and model, from the last estimate of
// a run. It includes the comparisons.
const known = new Map<string, number>();

export function rememberEstimate(e: {providerID: string; model: string; priced: boolean; photos: number; expectedUSD: number}) {
    if (e.priced && e.photos > 0 && e.expectedUSD > 0) known.set(`${e.providerID}|${e.model}`, e.expectedUSD / e.photos);
}

export const knownCostPerPhoto = (providerID: string, model: string) => known.get(`${providerID}|${model}`) ?? null;

/** After a price has changed, or for every provider without an id. */
export function forgetEstimate(providerID?: string) {
    for (const key of [...known.keys()]) {
        if (providerID === undefined || key.startsWith(`${providerID}|`)) known.delete(key);
    }
}
