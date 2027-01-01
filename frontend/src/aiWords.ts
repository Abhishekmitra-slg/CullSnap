// The words for the kinds of AI, so that every screen says them alike.
// aiWords.test.ts keeps our own words for the machinery off the screen.

/** The models that CullSnap downloads. "On this computer" says where, not who: a provider can be here too. */
export const OWN_MODEL = 'CullSnap’s model';

/** Where photos go while they are described or compared. */
export const ON_THIS_COMPUTER = 'on this computer';
export const sendingTo = (name: string) => `sending to ${name}`;
