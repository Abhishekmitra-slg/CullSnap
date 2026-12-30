import { describe, expect, it, vi } from 'vitest';
import { loadMediaURL, mediaURL } from './mediaURL';

vi.mock('../wailsjs/go/app/App', () => ({
    GetMediaURL: () => Promise.resolve('http://127.0.0.1:1234/media?secret=abc'),
}));

describe('mediaURL', () => {
    it('adds the encoded path to the address the app gave', async () => {
        await loadMediaURL();
        expect(mediaURL('/photos/a b&c#1.jpg')).toBe(
            'http://127.0.0.1:1234/media?secret=abc&path=%2Fphotos%2Fa%20b%26c%231.jpg',
        );
    });
});
