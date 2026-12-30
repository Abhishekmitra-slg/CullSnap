import { cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import { mediaURL } from '../mediaURL';
import { PersonPicture } from './PersonPicture';

vi.mock('../../wailsjs/go/app/App');
afterEach(cleanup);

const person = { id: 7, count: 2, thumbnail: '/group.jpg' };
const source = (container: HTMLElement) => container.querySelector('img')?.getAttribute('src');

describe('PersonPicture', () => {
    it('shows the face, and never the group photo before it', async () => {
        vi.mocked(App.GetPersonPicture).mockResolvedValue('/cache/face.jpg');
        const { container } = render(<PersonPicture person={person} />);
        expect(source(container)).toBeUndefined();
        await waitFor(() => expect(source(container)).toBe(mediaURL('/cache/face.jpg')));
        expect(App.GetPersonPicture).toHaveBeenCalledWith(7);
    });

    it.each([
        ['there is no face', () => Promise.resolve('')],
        ['loading fails', () => Promise.reject(new Error('disk'))],
    ])('shows a photo of the person when %s', async (_, answer) => {
        vi.mocked(App.GetPersonPicture).mockImplementation(answer);
        const { container } = render(<PersonPicture person={person} />);
        await waitFor(() => expect(source(container)).toBe('/group.jpg'));
    });

    it('does not make pictures for a folder that was left', async () => {
        let finish!: (path: string) => void;
        vi.mocked(App.GetPersonPicture).mockReset()
            .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }))
            .mockResolvedValue('/cache/new.jpg');
        const old = render(<>
            <PersonPicture person={person} />
            <PersonPicture person={{ ...person, id: 8 }} />
        </>);
        await waitFor(() => expect(App.GetPersonPicture).toHaveBeenCalledTimes(1));
        old.unmount();
        const { container } = render(<PersonPicture person={{ ...person, id: 9 }} />);
        finish('/cache/old.jpg');
        await waitFor(() => expect(source(container)).toBe(mediaURL('/cache/new.jpg')));
        expect(vi.mocked(App.GetPersonPicture).mock.calls).toEqual([[7], [9]]);
    });
});
