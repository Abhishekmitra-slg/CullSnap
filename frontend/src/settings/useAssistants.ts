import { useEffect, useState } from 'react';
import { GetAgents } from '../../wailsjs/go/app/App';
import type { AgentInfo } from '../backend';

// Shared so that the settings, their overview and the command box can't disagree:
// the backend refuses while assistants are off, and none may then lead to them.
export function useAssistants(again?: unknown): AgentInfo[] | null {
    const [agents, setAgents] = useState<AgentInfo[] | null>(null);
    useEffect(() => {
        GetAgents().then(list => setAgents(Array.isArray(list) ? list : null)).catch(() => setAgents(null));
    }, [again]);
    return agents;
}
