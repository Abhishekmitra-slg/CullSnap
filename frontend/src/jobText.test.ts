import { expect, it } from 'vitest';
import backend from '../../internal/app/jobs.go?raw';
import { jobName } from './jobText';

it('has a name for every kind of work the backend lists', () => {
    const kinds = [...backend.matchAll(/^\s*job\w+\s*=\s*"([a-z-]+)"/gm)].map(found => found[1]);

    expect(kinds).toContain('analysis');
    expect(kinds.filter(kind => jobName(kind) === 'Background work')).toEqual([]);
});
