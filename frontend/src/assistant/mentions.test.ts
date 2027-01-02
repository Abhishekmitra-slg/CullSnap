import {describe, expect, it} from 'vitest';
import {matching, mentionAt, mentionedPhotos} from './mentions';

const photos = ['IMG_1.jpg', 'IMG_12.jpg', 'beach.jpg', 'same.jpg', 'same.jpg']
    .map((name, i) => ({name, path: `/shoot/${i}/${name}`}));

describe('mentionAt', () => {
    it.each([
        ['@', 1, {start: 0, query: ''}],
        ['is @IM', 6, {start: 3, query: 'IM'}],
        ['a@b', 3, null],
        ['@one two', 8, null],
    ])('%s', (text, caret, want) => expect(mentionAt(text, caret)).toEqual(want));
});

it('lists names that begin with the query first', () => {
    expect(matching(photos, 'b').map(p => p.name)).toEqual(['beach.jpg']);
    expect(matching(photos, 'img_1').map(p => p.name)).toEqual(['IMG_1.jpg', 'IMG_12.jpg']);
});

describe('mentionedPhotos', () => {
    const none = new Map<string, string>();
    it.each([
        ['compare IMG_1.jpg, please.', ['/shoot/0/IMG_1.jpg']],
        ['IMG_1.jpg.xmp and xIMG_1.jpg', []],
        ['same.jpg', ['/shoot/3/same.jpg', '/shoot/4/same.jpg']],
        ['nothing named', []],
    ])('%s', (text, want) => expect(mentionedPhotos(text, photos, none)).toEqual(want));

    it('takes the chosen one of two with one name', () => {
        expect(mentionedPhotos('same.jpg', photos, new Map([['same.jpg', '/shoot/4/same.jpg']]))).toEqual(['/shoot/4/same.jpg']);
    });
});
