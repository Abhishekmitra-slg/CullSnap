import { useEffect, useState } from 'react';
import { GetHistogram } from '../../wailsjs/go/app/App';
import { reportError } from '../errorLog';
import styles from './InfoTab.module.css';

const STEPS = 64;
const HEIGHT = 48;

// The curves in the order of the counts, the colours drawn over the brightness.
const COLOURS = ['var(--color-histogram-red)', 'var(--color-histogram-green)', 'var(--color-histogram-blue)'];

/** The points of one curve in a box of STEPS - 1 by HEIGHT. */
function points(counts: number[], top: number): string {
    return counts.map((n, i) => `${i},${(HEIGHT - HEIGHT * Math.min(n / top, 1)).toFixed(1)}`).join(' ');
}

/**
 * How the brightness and the colours of a photo are spread. It is mounted only
 * while the Info tab is on screen, so that nothing is counted unseen.
 */
export function Histogram({ path, raw }: { path: string; raw: boolean }) {
    const [counted, setCounted] = useState<{ path: string; counts: number[] } | null>(null);

    useEffect(() => {
        let cancelled = false;
        (async () => {
            try {
                const counts = await GetHistogram(path);
                if (!cancelled) setCounted({ path, counts: counts ?? [] });
            } catch (e) {
                reportError('histogram', e);
            }
        })();
        return () => { cancelled = true; };
    }, [path]);

    if (counted?.path !== path || counted.counts.length !== 4 * STEPS) return null;
    const curve = (i: number) => counted.counts.slice(i * STEPS, (i + 1) * STEPS);
    // A burnt or black area fills one end step far above the rest, which would
    // flatten everything else, so the ends do not set the height.
    const top = Math.max(1, ...[0, 1, 2, 3].flatMap(i => curve(i).slice(1, -1)));

    return (
        <figure className={styles.histogram}>
            <svg
                viewBox={`0 0 ${STEPS - 1} ${HEIGHT}`}
                preserveAspectRatio="none"
                role="img"
                aria-label="Histogram of brightness, red, green and blue"
            >
                <polygon points={`0,${HEIGHT} ${points(curve(0), top)} ${STEPS - 1},${HEIGHT}`} fill="var(--color-on-overlay-2)" opacity="0.45" />
                {COLOURS.map((colour, i) => (
                    <polyline key={colour} points={points(curve(i + 1), top)} fill="none" stroke={colour} vectorEffect="non-scaling-stroke" />
                ))}
            </svg>
            {raw && <figcaption>Histogram of the preview in the file</figcaption>}
        </figure>
    );
}
