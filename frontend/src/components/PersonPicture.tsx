import { useEffect, useState } from 'react';
import { GetPersonPicture } from '../../wailsjs/go/app/App';
import { reportError } from '../errorLog';
import { mediaURL } from '../mediaURL';

interface Props {
    person: {
        id: number;
        /** Number of photos. */
        count: number;
        /** A whole photo of the person, for when there is no picture of the face. */
        thumbnail: string;
    };
}

/** Ends when all earlier pictures are done. Each can take a whole photo to make, so
 *  they are requested one by one, and those of a folder that was left are not. */
let queue = Promise.resolve();

/** The face of a person, cut out of one of their photos. */
export function PersonPicture({ person }: Props) {
    const { id, count, thumbnail } = person;
    const [picture, setPicture] = useState<string | null>(null);

    // A merge changes the count, and can bring a better picture.
    useEffect(() => {
        let stale = false;
        queue = queue.then(async () => {
            if (stale) return;
            try {
                const path = await GetPersonPicture(id);
                if (!stale) setPicture(path ? mediaURL(path) : thumbnail);
            } catch (err) {
                reportError('picture of a person', err);
                if (!stale) setPicture(thumbnail);
            }
        });
        return () => { stale = true; };
    }, [id, count, thumbnail]);

    // Nothing until then: a group photo that turns into a face would be confusing.
    return picture ? <img src={picture} alt="" /> : null;
}
