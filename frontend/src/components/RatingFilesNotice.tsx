import { useEffect } from 'react';
import type { RatingFiles } from '../hooks/useRatingFiles';
import { Notice } from './Notice';

const TEXT = {
    announce: () => 'CullSnap now also saves star ratings in .xmp files beside the photos.',
    differ: (n: number) => n === 1
        ? '1 photo has other stars in its .xmp file. Keeping CullSnap’s stars writes them over the file’s.'
        : `${n} photos have other stars in their .xmp files. Keeping CullSnap’s stars writes them over the files’.`,
    failed: (n: number) => `The stars of ${n === 1 ? '1 photo' : `${n} photos`} could not be saved beside ${n === 1 ? 'it' : 'them'}. They are kept in CullSnap.`,
    earlier: (n: number) => n === 1
        ? '1 rating from earlier is only in CullSnap.'
        : `${n} ratings from earlier are only in CullSnap.`,
};

/** The one message about the .xmp files of the open folder, with its answers. */
export function RatingFilesNotice({ files, onOpenSettings }: { files: RatingFiles; onOpenSettings: () => void }) {
    const { question, busy, onScreen } = files;
    // Only here is the question really in front of the person: another message can
    // take this place. Again for each new reading of the state.
    useEffect(() => {
        if (question?.kind === 'differ') onScreen();
    }, [question, onScreen]);
    if (!question) return null;
    return (
        <Notice onDismiss={files.dismiss} actions={(
            <>
                {question.kind === 'announce' && (
                    <button className="btn" onClick={() => { files.dismiss(); onOpenSettings(); }}>Open Settings</button>
                )}
                {question.kind === 'differ' && (
                    <>
                        <button className="btn" disabled={busy} onClick={files.useFileStars}>Use the files’ stars</button>
                        <button className="btn" disabled={busy} onClick={files.keepOwnStars}>Keep CullSnap’s stars</button>
                    </>
                )}
                {question.kind === 'earlier' && (
                    <button className="btn" disabled={busy} onClick={files.saveEarlier}>
                        {question.count === 1 ? 'Save it beside the photo' : 'Save them beside the photos'}
                    </button>
                )}
            </>
        )}>
            {TEXT[question.kind](question.count)}
        </Notice>
    );
}
