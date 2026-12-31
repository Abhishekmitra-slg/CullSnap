import type { RatingFiles } from '../hooks/useRatingFiles';
import type { ToastMessage } from '../ui/Toast/toast';
import { useToast } from '../ui/Toast/useToast';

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

    const answers = (): Pick<ToastMessage, 'action' | 'otherAction'> => {
        switch (question?.kind) {
        case 'announce':
            return { action: { label: 'Open Settings', onClick: () => { files.dismiss(); onOpenSettings(); } } };
        case 'differ':
            return {
                action: { label: 'Use the files’ stars', onClick: files.useFileStars, disabled: busy },
                otherAction: { label: 'Keep CullSnap’s stars', onClick: files.keepOwnStars, disabled: busy },
            };
        case 'earlier':
            return {
                action: {
                    label: question.count === 1 ? 'Save it beside the photo' : 'Save them beside the photos',
                    onClick: files.saveEarlier,
                    disabled: busy,
                },
            };
        default:
            return {};
        }
    };

    useToast(question && {
        title: 'Star ratings',
        detail: TEXT[question.kind](question.count),
        kind: question.kind === 'failed' ? 'error' : 'info',
        // A question waits for its answer.
        duration: 0,
        about: question.key,
        // The backend takes a star key as an answer only to what was on screen.
        shown: question.kind === 'differ' ? { on: question.reading, tell: onScreen } : undefined,
        ...answers(),
    }, files.dismiss);

    return null;
}
