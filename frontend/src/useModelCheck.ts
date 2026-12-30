import { useEffect, useState } from 'react';
import { EventsOn } from '../wailsjs/runtime/runtime';

/**
 * Follows the check of the photo description model. It reads gigabytes when the
 * files are new to the app, which can take minutes without any other sign of life.
 * Returns the percentage that was read, or null when no check is running.
 */
export function useModelCheck(): number | null {
    const [percent, setPercent] = useState<number | null>(null);
    useEffect(() => EventsOn('vlm:model-check', (value: number) => {
        // The backend always ends with 100, also if the check failed.
        setPercent(value >= 100 ? null : value);
    }), []);
    return percent;
}
