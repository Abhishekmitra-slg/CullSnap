import { describe, expect, it } from 'vitest';
import { baseName } from './paths';

describe('baseName', () => {
    it.each([
        ['/Users/a/Pictures/IMG_1.jpg', 'IMG_1.jpg'],
        ['C:\\Users\\a\\Pictures\\IMG_1.jpg', 'IMG_1.jpg'],
        ['C:/Users/a\\Pictures/IMG_1.jpg', 'IMG_1.jpg'],
        ['\\\\nas\\photos\\2026', '2026'],
        ['C:\\Users\\a\\Pictures\\', 'Pictures'],
        ['D:\\', 'D:'],
        ['/', '/'],
        ['/photos/a\\b.jpg', 'a\\b.jpg'],
        ['IMG_1.jpg', 'IMG_1.jpg'],
        ['', ''],
    ])('of %j is %j', (path, name) => {
        expect(baseName(path)).toBe(name);
    });
});
