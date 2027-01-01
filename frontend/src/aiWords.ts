// The words for the kinds of AI, so that every screen says them alike.
// aiWords.test.ts keeps our own words for the machinery off the screen.

/** The models that CullSnap downloads. "On this computer" says where, not who: a provider can be here too. */
export const OWN_MODEL = 'CullSnap’s model';

/** All of them together, for what several of them do. */
export const OWN_MODELS = 'CullSnap’s models';

/** Where photos go while they are described or compared. */
export const ON_THIS_COMPUTER = 'on this computer';
export const sendingTo = (name: string) => `sending to ${name}`;

// The backend's names for the states of the description model, in words.
const MODEL_STATES: Record<string, string> = {
    unavailable: 'Not available',
    off: 'Downloaded',
    starting: 'Loading',
    ready: 'Loaded',
    idle: 'Loaded',
    busy: 'Describing photos',
    shutting_down: 'Stopping',
    crashed: 'Stopped unexpectedly',
    error: 'Failed',
};

/** What the description model is doing. Without a model there is nothing to say but that. */
export function modelStateText(state: string, downloaded: boolean): string {
    return downloaded ? MODEL_STATES[state] ?? 'Unknown' : 'Not downloaded';
}
