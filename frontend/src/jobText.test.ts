import { expect, it } from 'vitest';
import { jobName } from './jobText';

// The kinds of jobs are declared in the packages that run them.
const backend = Object.values(
    import.meta.glob<string>(['../../internal/*/*.go', '!../../internal/*/*_test.go'], { query: '?raw', import: 'default', eager: true }),
).join('\n');

it('has a name for every kind of work the backend lists', () => {
    const kinds = [...backend.matchAll(/^\s*(?:const\s+)?[jJ]ob[A-Z]\w*\s*=\s*"([a-z-]+)"/gm)].map(found => found[1]);

    expect(kinds).toEqual(expect.arrayContaining(['analysis', 'export', 'scan', 'vlm-model-download']));
    expect(kinds.filter(kind => jobName(kind) === 'Background work')).toEqual([]);
});
