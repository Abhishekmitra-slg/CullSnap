// The sentences of the record of who did what. The backend sends what happened
// and who did it as fixed words and numbers, and this is the one place that reads
// them.
import {OWN_MODEL, OWN_MODELS} from '../aiWords';
import type {HistoryLine, ResultMaker} from '../backend';

/** The key=value pairs of a value. */
function pairs(value: string): Record<string, string> {
    return Object.fromEntries(value.split(' ').map(part => part.split('=')).filter(part => part.length === 2));
}

const CLEARED: Record<string, string> = {
    scores: 'Scores deleted',
    faces: 'Faces deleted',
    description: 'Description deleted',
    ranking: 'Ranking deleted',
};

const BECAUSE: Record<string, string> = {
    file_changed: 'because the file changed',
    photo_gone: 'because the photo is gone',
    outdated: 'because it was out of date',
};

const FLAGS: Record<string, string> = {pick: 'Picked', reject: 'Rejected', none: 'Mark removed'};

/** What a line says happened. */
export function actionText({action, value}: HistoryLine): string {
    const of = pairs(value);
    switch (action) {
    case 'scored': return 'Scored';
    case 'faces': {
        const faces = Number(of.faces ?? 0);
        return faces === 0 ? 'No faces found' : `${faces} ${faces === 1 ? 'face' : 'faces'} found`;
    }
    case 'described': return of.copied ? 'Description copied from the other file' : 'Described';
    case 'ranked': return `Ranked ${of.rank} of ${of.of}`;
    case 'cleared': return [CLEARED[of.what] ?? 'Results deleted', BECAUSE[of.why]].filter(Boolean).join(' ');
    case 'flag': return FLAGS[value] ?? 'Marked';
    case 'stars': return value === '0' ? 'Stars removed' : `${value} ${value === '1' ? 'star' : 'stars'}`;
    case 'keep': return value === 'goes' ? 'Set to be moved with similar shots' : 'Set to stay among similar shots';
    case 'suggested': return 'Mark suggested';
    case 'dismissed': return 'Suggestion dismissed';
    case 'moved': return value === 'duplicates' ? 'Moved with similar shots' : 'Moved to rejects';
    case 'moved_back': return 'Moved back';
    case 'not_moved': return 'Not moved';
    case 'missing': return 'Found missing after a move';
    case 'exported': return 'Exported';
    default: return 'Changed';
    }
}

/** Who did it. */
export function sourceText({kind, name, model, action}: HistoryLine): string {
    switch (kind) {
    case 'own':
        // A description and a ranking come from one model, which has a name.
        if (model && (action === 'described' || action === 'ranked')) return `${OWN_MODEL} (${model})`;
        // Without a model it is the app's own upkeep.
        return model ? OWN_MODELS : 'CullSnap';
    case 'provider': return [name, model].filter(Boolean).join(' ');
    case 'person': return 'you';
    case 'file': return 'another program';
    default: return name;
    }
}

const dateFormat = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium', timeStyle: 'short'});

export const timeText = (at: number) => dateFormat.format(new Date(at));

const dayFormat = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium'});

/** Whether two known times are on the same day, here. */
export const sameDay = (a: number, b: number) => a > 0 && b > 0 && new Date(a).toDateString() === new Date(b).toDateString();

/** The heading over a maker's results: who, and the day where it is known. */
export function makerText({kind, name, model, at}: ResultMaker): string {
    const who = kind === 'own' ? OWN_MODELS : sourceText({kind, name, model, action: ''} as HistoryLine);
    return [who, at > 0 ? dayFormat.format(new Date(at)) : ''].filter(Boolean).join(' · ');
}
