import type { RatingFiles } from '../hooks/useRatingFiles';
import { Notice } from './Notice';

const TEXT = {
    differ: (n: number) => n === 1
        ? '1 photo has other stars in its .xmp file.'
        : `${n} photos have other stars in their .xmp files.`,
    failed: (n: number) => `The stars of ${n === 1 ? '1 photo' : `${n} photos`} could not be saved beside ${n === 1 ? 'it' : 'them'}. They are kept in CullSnap.`,
    earlier: (n: number) => n === 1
        ? '1 rating from earlier is only in CullSnap.'
        : `${n} ratings from earlier are only in CullSnap.`,
};

/** The one message about the .xmp files of the open folder, with its answers. */
export function RatingFilesNotice({ files }: { files: RatingFiles }) {
    const { question, busy } = files;
    if (!question) return null;
    return (
        <Notice onDismiss={files.dismiss} actions={(
            <>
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
