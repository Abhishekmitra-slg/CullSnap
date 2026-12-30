import {describe, expect, it} from 'vitest';
import tokens from './tokens.css?raw';
import base from './base.css?raw';
import index from '../index.css?raw';

/** The colour tokens declared by the rule with this selector. */
function palette(selector: string): Record<string, string> {
    const rule = tokens.split('}').find(part => part.includes(`${selector} {`));
    if (!rule) throw new Error(`no rule for ${selector}`);
    return Object.fromEntries([...rule.matchAll(/--color-([a-z0-9-]+): (#[0-9a-f]{6});/g)].map(m => [m[1], m[2]]));
}

/** WCAG 2.2 relative luminance. */
function luminance(colour: string): number {
    const [r, g, b] = [1, 3, 5].map(at => {
        const c = parseInt(colour.slice(at, at + 2), 16) / 255;
        return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
    const [dark, light] = [luminance(a), luminance(b)].sort((x, y) => x - y);
    return (light + 0.05) / (dark + 0.05);
}

const themes = {dark: palette("[data-theme='dark']"), light: palette("[data-theme='light']")};
const surfaces = ['canvas', 'base', 'surface', 'raised', 'hover'];
const pairs: [string, string[], number][] = [
    ...['text', 'text-2', 'text-3', 'pick', 'reject', 'star', 'ai'].map(
        (colour): [string, string[], number] => [colour, surfaces, 4.5]),
    ['text', ['press'], 4.5],
    ['text-2', ['press'], 4.5],
    ['control-line', ['canvas', 'base', 'surface', 'raised'], 3],
    ['focus', surfaces, 3],
    ['on-primary', ['primary', 'primary-hover'], 4.5],
    ['on-danger', ['danger'], 4.5],
    ['on-pick', ['pick'], 4.5],
    // Error text is also the fill of a button with main-button text.
    ['on-primary', ['reject'], 4.5],
];

describe.each(Object.entries(themes))('%s theme', (_name, colours) => {
    it.each(pairs)('%s is readable on %s', (foreground, backgrounds, minimum) => {
        for (const background of backgrounds) {
            expect(colours[foreground], foreground).toBeDefined();
            expect(colours[background], background).toBeDefined();
            expect(contrast(colours[foreground], colours[background]), `on ${background}`).toBeGreaterThanOrEqual(minimum);
        }
    });

    it('keeps the window around photos without a tint', () => {
        for (const name of [...surfaces, 'press', 'line', 'control-line', 'text', 'text-2', 'text-3', 'primary']) {
            const [r, g, b] = [1, 3, 5].map(at => colours[name].slice(at, at + 2));
            expect([g, b], name).toEqual([r, r]);
        }
    });
});

it.each([['index.css', index], ['base.css', base]])('%s takes every colour from the tokens', (_name, css) => {
    const rules = css.replace(/\/\*[\s\S]*?\*\//g, '');
    expect(rules.length).toBeGreaterThan(100);
    expect(rules.match(/#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(|:[^;{]*\b(white|black)\b(?!-)/g)).toBeNull();
});
