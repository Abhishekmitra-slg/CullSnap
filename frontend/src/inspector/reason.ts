/** The measured parts of a score, from 0 to 1. A part that is 0 was not measured. */
export interface Parts {
    aesthetic: number;
    composition: number;
    sharpness: number;
    face: number;
    faces: number;
    description: string;
}

// The limits are those the photo view uses for the colour of a face: from GOOD on a
// part is a strength, below WEAK it is a fault, and in between nothing is claimed.
export const GOOD = 0.8;
export const WEAK = 0.5;

interface Phrase {
    says: (parts: Parts) => boolean;
    text: (parts: Parts) => string;
}

const measuredBelow = (value: number, limit: number) => value > 0 && value < limit;

export const strengths: Phrase[] = [
    { says: p => p.sharpness >= GOOD, text: () => 'sharp' },
    { says: p => p.composition >= GOOD, text: () => 'well composed' },
    { says: p => p.aesthetic >= GOOD, text: () => 'good looking' },
];

export const faults: Phrase[] = [
    { says: p => measuredBelow(p.sharpness, WEAK), text: () => 'Not very sharp.' },
    { says: p => measuredBelow(p.composition, WEAK), text: () => 'The composition is weak.' },
    { says: p => measuredBelow(p.aesthetic, WEAK), text: () => 'The look scores low.' },
    // The measure is of the sharpest face, so below the limit every face is soft.
    { says: p => p.faces > 0 && measuredBelow(p.face, WEAK), text: p => (p.faces === 1 ? 'The face is soft.' : 'No face is sharp.') },
];

/** The first sentence of a text, and what follows it. */
export function firstSentence(text: string): [string, string] {
    const trimmed = text.trim();
    const sentence = /^[\s\S]*?[.!?]+(?=\s|$)/.exec(trimmed)?.[0] ?? trimmed;
    return [sentence, trimmed.slice(sentence.length).trim()];
}

/**
 * Says in words why a photo has its score: what the description model wrote first,
 * or else what the measured parts show. It claims nothing beyond those numbers.
 */
export function reasonFor(parts: Parts): string {
    const [written] = firstSentence(parts.description);
    if (written) return written;

    const good = strengths.filter(s => s.says(parts)).map(s => s.text(parts));
    const sentences: string[] = [];
    if (good.length > 0) {
        const list = good.length > 1 ? `${good.slice(0, -1).join(', ')} and ${good[good.length - 1]}` : good[0];
        sentences.push(`${list.charAt(0).toUpperCase()}${list.slice(1)}.`);
    }
    sentences.push(...faults.filter(f => f.says(parts)).map(f => f.text(parts)));
    return sentences.join(' ') || 'Nothing stands out.';
}
