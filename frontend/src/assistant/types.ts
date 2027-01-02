// What the assistant's screens are told, and what they show. The backend sends
// facts, as events (AG-5 sends them); every sentence is made here.

/** The state of the one session, see design-agents.md 7.2. */
export type SessionState = 'off' | 'starting' | 'signin' | 'ready' | 'working' | 'stopping' | 'ended';

/** agent:state */
export interface StateEvent {
    state: SessionState;
    /** Why a session ended, in one plain sentence of CullSnap's. */
    reason?: string;
}

/** agent:text: the next piece of what the assistant writes. */
export interface TextEvent {
    turn: number;
    text: string;
}

/** What a step of the assistant did, in CullSnap's terms, never in the agent's words. */
export type StepAction = 'look' | 'read' | 'suggest' | 'mark' | 'other';

/** agent:step: one tool call, sent when it starts and again when it is done. */
export interface StepEvent {
    turn: number;
    id: string;
    action: StepAction;
    /** How many photos it is about, 0 if it is about none. */
    photos: number;
    done: boolean;
}

/** agent:proposal: the suggestions of one turn, sent again as they change. */
export interface ProposalEvent {
    turn: number;
    run: number;
    picks: number;
    rejects: number;
    ratings: number;
    /** Rows that would change a mark the person made. */
    yours: number;
    /** Rows of photos marked otherwise since, left as they are. */
    changed: number;
    /** "marked" and "taken_back" have nothing to decide: the assistant set the marks itself. */
    state: 'open' | 'applied' | 'dismissed' | 'outdated' | 'marked' | 'taken_back';
    /** Marks the assistant set itself that can be taken back. */
    marked?: number;
    /** How many were applied, once state is "applied". */
    applied?: number;
}

/** agent:request: a step the assistant asks the person to take. */
export interface RequestEvent {
    turn: number;
    id: string;
    /** CullSnap's own sentence, never the agent's: "Claude asks to move 43 rejected photos aside." */
    title: string;
    /** The agent's words, shown apart as its reason. */
    reason?: string;
    state: 'open' | 'closed';
    /** What became of it, once closed: "Moved 41 of 43", "Declined". */
    outcome?: string;
    /** The step that is asked for, and what it is about. */
    kind: 'rejects' | 'similar' | 'export' | 'paid_analysis' | 'keep' | 'ratings' | 'name' | 'hide' | 'merge'
        | 'open' | 'import' | 'cloud' | 'setting' | 'install' | 'show';
    folder: string;
    files?: readonly string[];
    scope?: 'missing' | 'picked' | 'all';
    people?: readonly number[];
    name?: string;
    /** What a setting should become. */
    value?: string;
    /** Of a connected program only: its name, when it asked and when the request ends. */
    from?: string;
    made?: string;
    ends?: string;
}

/** agent:limit: a limit of 7.5 was reached. */
export interface LimitEvent {
    turn: number;
    what: 'calls' | 'pictures' | 'suggestions' | 'time' | 'budget' | 'month';
    /** What "Continue" allows more of: as much again, in minutes for time. */
    more: number;
    /** In cents: what a conversation with CullSnap's own assistant has used up. */
    limit?: number;
    /** Whose budget for the month is used up. */
    provider?: string;
}

/** agent:cost: what a conversation with CullSnap's own assistant has cost and may cost, in cents. */
export interface Cost {
    spent: number;
    limit: number;
}

/** agent:show: photos the assistant offers to show. Nothing changes until the person asks. */
export interface ShowEvent {
    turn: number;
    files: readonly string[];
}

/** agent:usage: how far the limits are used. */
export interface Usage {
    calls: number;
    maxCalls: number;
    pictures: number;
    maxPictures: number;
}

/** One entry of the conversation. An entry that changes is a new object. */
export type Item =
    | {kind: 'prompt'; key: string; text: string}
    | {kind: 'text'; key: string; turn: number; text: string}
    | {kind: 'steps'; key: string; turn: number; steps: readonly StepEvent[]}
    | {kind: 'proposal'; key: string; proposal: ProposalEvent}
    | {kind: 'requests'; key: string; turn: number; requests: readonly RequestEvent[]}
    | {kind: 'limit'; key: string; limit: LimitEvent; passed?: boolean}
    | {kind: 'show'; key: string; turn: number; files: readonly string[]};

/** Whom the conversation is with, and the folder it is about. */
export interface Subject {
    agent: string;
    folder: string;
}

export interface Snapshot {
    subject: Subject | null;
    state: SessionState;
    reason: string;
    items: readonly Item[];
    usage: Usage | null;
    cost: Cost | null;
    /** Whether old entries were dropped to bound memory. */
    clipped: boolean;
    /** Whether the assistant marks photos itself; off in every new conversation. */
    direct: boolean;
}
