// What the guide leaves out on purpose, each with the reason. scripts/guide.ts
// fails for anything new that is neither on a page nor here. Put something here
// only if a person using CullSnap has no use for knowing it.

/** Methods of the backend that are no feature of their own, by reason. */
export const METHODS_LEFT_OUT: Readonly<Record<string, readonly string[]>> = {
    'starts and ends the app': ['Startup', 'Shutdown'],
    // AG-6 puts the assistant on screen and takes this away with the page it adds.
    'the assistant, not yet in the app': [
        'StartAssistant', 'StopAssistant', 'AskAssistant', 'CancelAssistantTurn', 'ContinueAssistant', 'SignInAgent',
        'GetAssistantModels', 'SetAssistantModel', 'GetProposal', 'GetOpenProposals', 'SetProposalChoices',
        'DismissProposal', 'GetAssistantRecord', 'GetAgents', 'GetAgentAgreement', 'InstallAgent', 'RemoveAgent', 'EnableAgent', 'FindAgents', 'AddFoundAgent', 'ChooseCustomAgent', 'AddCustomAgent', 'GetAgentConsent',
    ],
};

/** Files of src that show words but belong to no feature, by reason. "/" at the end is a folder. */
export const FILES_LEFT_OUT: Readonly<Record<string, readonly string[]>> = {
    'the guide itself': ['guide/'],
    'pictures for the interface tests': ['gallery/'],
    // These two are checked one by one: each command and each setting belongs to a page.
    'lists that the pages are made from': ['commands.ts', 'settings/settings.ts'],
    'parts that every screen uses': ['ui/', 'platform.ts', 'settings/fields.tsx'],
    // AG-6 puts it on screen and takes this line away with the page it adds.
    'the assistant, not yet in the app': ['assistant/'],
    'names of keys': ['shortcuts.ts', 'hooks/useActivePhoto.ts', 'hooks/useShortcuts.ts'],
};
