import { useEffect, useState } from 'react';
import { GetAgents, GetOwnAssistant } from '../../wailsjs/go/app/App';
import { OWN_ASSISTANT, OWN_ASSISTANT_NAME } from '../aiWords';
import type { AgentInfo } from '../backend';

/** An assistant that can be talked to. */
export type AssistantChoice = AgentInfo & {
    /** What a conversation may cost, where it is counted in money. */
    limitUSD?: number;
};

// CullSnap's own assistant is asked for apart: the backend refuses while it is
// not offered, and that must not hide the other assistants.
async function ownAssistant(): Promise<AssistantChoice[]> {
    try {
        const own = await GetOwnAssistant();
        if (!own?.tested || !own.agreed) return [];
        const provider = own.providers.find(one => one.id === own.providerID);
        return [{id: OWN_ASSISTANT, name: OWN_ASSISTANT_NAME, sendsTo: provider?.name ?? own.sendsTo, setUp: true,
            limitUSD: own.priced && !own.free ? own.limitUSD : undefined} as AssistantChoice];
    } catch {
        return [];
    }
}

// Shared so that the settings, their overview and the command box can't disagree:
// the backend refuses while assistants are off, and none may then lead to them.
export function useAssistants(again?: unknown): AssistantChoice[] | null {
    const [agents, setAgents] = useState<AssistantChoice[] | null>(null);
    useEffect(() => {
        GetAgents()
            .then(async list => setAgents(Array.isArray(list) ? [...await ownAssistant(), ...list] : null))
            .catch(() => setAgents(null));
    }, [again]);
    return agents;
}
