// The words of the setup sheet. The keys of SEES are the lines that
// GetAgentConsent names (internal/actions/sees.go).

export const SEES: Record<string, string> = {
    pictures: 'small copies of the photos of the folder you ask about',
    faces: 'close-ups of faces at full detail',
    people: 'which photos show the same person, without names',
    exposure: 'for each photo the kind of file, its size in pixels and bytes, and capture time and exposure',
    marks: 'your picks, rejects and stars, and which photos you exported',
    ai: 'scores and descriptions from AI analysis, groups of similar shots and the number of faces',
    instructions: 'your instructions for judging photos',
};

export const WRITTEN = 'what you write to it';

export const NOT_SENT = 'your original files, file and folder names, places, or people’s names.';

export const CUSTOM = 'CullSnap can’t switch off what this program can do by itself. It can read and change any file you can.';

export const unchecked = (name: string) =>
    `CullSnap has not tried switching off ${name}’s own tools with this version.`;

export const onWindows = (name: string) =>
    `On Windows, nothing but these settings keeps ${name} away from your other files.`;

export const locked = (name: string) =>
    `Your computer keeps ${name} away from your photos and other files. It can use the internet.`;

// The lock of Linux does not stop a program from asking another that already
// runs, so its sentence says only what it does.
export const lockedOnLinux = (name: string) =>
    `Your computer stops ${name} from opening your photos and other files itself. It can use the internet and talk to programs that already run.`;

export const STORED_KEYS =
    'A program that can run commands could read the API keys saved in CullSnap. Use keys with a spending limit.';
