// What the guide leaves out on purpose, each with the reason. scripts/guide.ts
// fails for anything new that is neither on a page nor here. Put something here
// only if a person using CullSnap has no use for knowing it.

/** Methods of the backend that are no feature of their own, by reason. */
export const METHODS_LEFT_OUT: Readonly<Record<string, readonly string[]>> = {
    'starts and ends the app': ['Startup', 'Shutdown'],
    // The change that switches assistants on takes this away with the page it adds.
    'the assistant, not yet in the app': [
        'StartAssistant', 'StopAssistant', 'AskAssistant', 'CancelAssistantTurn', 'ContinueAssistant', 'SignInAgent',
        'GetAssistantModels', 'GetAssistantPhotos', 'SetAssistantModel', 'SetAssistantMarksDirectly', 'UndoAssistantMarks', 'GetProposal', 'GetOpenProposals', 'SetProposalChoices',
        'DismissProposal', 'GetAgentRequests', 'DeclineAgentRequest', 'AcknowledgeAgentRequest', 'GetAssistantRecord', 'GetAgents', 'GetAgentAgreement', 'InstallAgent', 'RemoveAgent', 'EnableAgent', 'FindAgents', 'AddFoundAgent', 'ChooseCustomAgent', 'AddCustomAgent', 'GetAgentConsent',
    ],
    // The change that switches connecting on takes these away with the page it adds.
    'connected programs, not yet switched on': [
        'GetConnections', 'GetConnectionConsent', 'AddConnection', 'PauseConnection', 'ResumeConnection', 'RemoveConnection',
        'SetConnectionFolders', 'ChooseConnectionFolder', 'RemoveConnectionFolder', 'SetConnectionPermission', 'GetConnectionEntry',
        'GetCommandInstall', 'InstallCommand', 'RemoveCommand',
    ],
    // Hidden until it has been tried with a real key.
    'CullSnap’s own assistant, not yet offered': [
        'GetOwnAssistant', 'TestOwnAssistant', 'GetOwnAssistantConsent', 'AgreeToOwnAssistant',
        'WithdrawOwnAssistantConsent', 'SetOwnAssistantLimit',
    ],
};

/** Settings that no page names, by reason. */
export const SETTINGS_LEFT_OUT: Readonly<Record<string, readonly string[]>> = {
    // Hidden until assistants are switched on, which comes with their page.
    'the assistant, not yet in the app': ['assistants'],
    'connected programs, not yet switched on': ['connectedPrograms'],
};

/** Files of src that show words but belong to no feature, by reason. "/" at the end is a folder. */
export const FILES_LEFT_OUT: Readonly<Record<string, readonly string[]>> = {
    'the guide itself': ['guide/'],
    'pictures for the interface tests': ['gallery/'],
    // These two are checked one by one: each command and each setting belongs to a page.
    'lists that the pages are made from': ['commands.ts', 'settings/settings.ts'],
    'parts that every screen uses': ['ui/', 'platform.ts', 'settings/fields.tsx'],
    // Hidden until assistants are switched on, which comes with their page.
    'the assistant, not yet in the app': ['assistant/', 'review/'],
    'connected programs, not yet switched on': ['connect/'],
    'names of keys': ['shortcuts.ts', 'hooks/useActivePhoto.ts', 'hooks/useShortcuts.ts'],
};
