import { describe, expect, it } from 'vitest';
import { History, stepTitle, type FileChange, type Step } from './history';

const pick = (path: string): FileChange => ({ path, flag: { from: 'none', to: 'pick' } });
const count = (paths: string[]) => paths.length;
const name = (path: string) => path.slice(path.lastIndexOf('/') + 1);

describe('History', () => {
    it('records nothing for a mark that changed nothing', () => {
        const history = new History();
        expect(history.record([{ path: '/a', flag: { from: 'pick', to: 'pick' }, stars: { from: 2, to: 2 } }])).toBeNull();
        expect(history.next('undo')).toBeUndefined();
    });

    it('joins the marks of one step, and a file marked twice starts where it first did', () => {
        const history = new History();
        history.asOneStep(() => {
            history.record([pick('/a')]);
            history.record([{ path: '/a', flag: { from: 'pick', to: 'reject' } }, pick('/b')]);
        });
        expect(history.next('undo')).toEqual({
            kind: 'marks', changes: [{ path: '/a', flag: { from: 'none', to: 'reject' } }, pick('/b')],
        });
    });

    it('keeps 200 steps', () => {
        const history = new History();
        for (let i = 0; i < 250; i++) history.record([pick(`/${i}`)]);
        let kept = 0;
        while (history.take('undo')) kept++;
        expect(kept).toBe(200);
    });

    it('starts over for another folder, not for the same one read again', () => {
        const history = new History();
        history.enter('/p');
        history.opened();
        history.record([pick('/p/a')]);
        history.enter('/p');
        history.opened();
        expect(history.next('undo')).toBeDefined();
        history.enter('/q');
        history.opened();
        expect(history.next('undo')).toBeUndefined();
    });

    it('records and takes back nothing while a folder is being read', () => {
        const history = new History();
        history.record([pick('/a')]);
        history.enter('');
        expect(history.next('undo')).toBeUndefined();
        expect(history.record([pick('/b')])).toBeNull();
    });

    it('forgets what could not be saved, and a step with nothing left', () => {
        const history = new History();
        const step = history.record([pick('/a'), pick('/b')])!;
        history.forget(step, ['/a'], 'flag');
        expect(history.next('undo')).toEqual({ kind: 'marks', changes: [pick('/b')] });
        history.forget(step, ['/b'], 'flag');
        expect(history.next('undo')).toBeUndefined();
    });

    // A move that could be put back only in part leaves the rest to the sidebar,
    // and that press drops the step of the batch before it: better no step than
    // one that puts back a batch nobody asked for.
    it('keeps no step for a batch that a second press of the button may reach', () => {
        const history = new History();
        history.recordMove('', 'rejects', 'first');
        history.recordMove('', 'rejects', 'second');
        history.dropMove('', 'rejects');
        history.dropMove('', 'rejects');
        expect(history.next('undo')).toBeUndefined();
    });

    it('drops the newest move of a kind and what could be redone', () => {
        const history = new History();
        history.recordMove('', 'rejects', 'first');
        history.recordMove('', 'similar', 'other');
        history.recordMove('', 'rejects', 'second');
        history.put('redo', { kind: 'marks', changes: [pick('/a')] });
        history.dropMove('', 'rejects');
        expect(history.next('redo')).toBeUndefined();
        expect([history.take('undo'), history.take('undo'), history.take('undo')]).toEqual([
            { kind: 'move', of: 'similar', title: 'other' }, { kind: 'move', of: 'rejects', title: 'first' }, undefined,
        ]);
    });
});

describe('stepTitle', () => {
    const marks = (...changes: FileChange[]): Step => ({ kind: 'marks', changes });
    const flag = (from: 'pick' | 'reject' | 'none', to: 'pick' | 'reject' | 'none', path = '/s/a.jpg'): FileChange =>
        ({ path, flag: { from, to } });

    it.each<[string, Step]>([
        ['Pick a.jpg', marks(flag('none', 'pick'))],
        ['Reject 2 photos', marks(flag('none', 'reject'), flag('pick', 'reject', '/s/b.jpg'))],
        ['Unpick a.jpg', marks(flag('pick', 'none'))],
        ['Unreject a.jpg', marks(flag('reject', 'none'))],
        ['Mark 2 photos', marks(flag('pick', 'none'), flag('reject', 'none', '/s/b.jpg'))],
        ['1 star on a.jpg', marks({ path: '/s/a.jpg', stars: { from: 0, to: 1 } })],
        ['4 stars on a.jpg', marks({ path: '/s/a.jpg', stars: { from: 1, to: 4 } })],
        ['Clear the stars of a.jpg', marks({ path: '/s/a.jpg', stars: { from: 4, to: 0 } })],
        ['Move 3 rejects', { kind: 'move', of: 'rejects', title: 'Move 3 rejects' }],
    ])('says %s', (title, step) => {
        expect(stepTitle(step, count, name)).toBe(title);
    });
});

describe('marks an assistant set itself', () => {
    it('makes the marks of one run one step, named after who set them', () => {
        const history = new History();
        history.record([pick('/p/a.jpg')], 'Claude', 7);
        history.record([pick('/p/b.jpg')], 'Claude', 7);
        const step = history.take('undo') as Extract<Step, {kind: 'marks'}>;
        expect(step.changes.map(c => c.path)).toEqual(['/p/a.jpg', '/p/b.jpg']);
        expect(stepTitle(step, count, name)).toBe('2 marks by Claude');
        expect(history.next('undo')).toBeUndefined();
    });

    it('keeps another run, and a mark made in between, apart', () => {
        const history = new History();
        history.record([pick('/p/a.jpg')], 'Claude', 7);
        history.record([pick('/p/b.jpg')], 'Claude', 8);
        history.record([pick('/p/c.jpg')]);
        history.record([pick('/p/d.jpg')], 'Claude', 8);
        const sizes = [];
        while (history.next('undo')) sizes.push((history.take('undo') as Extract<Step, {kind: 'marks'}>).changes.length);
        expect(sizes).toEqual([1, 1, 1, 1]);
    });
});
