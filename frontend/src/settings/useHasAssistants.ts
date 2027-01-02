import { useEffect, useState } from 'react';
import { GetAgents } from '../../wailsjs/go/app/App';

// Shared so that the settings and the command box can't disagree: the backend
// refuses while assistants are off, and neither may then lead to the section.
export function useHasAssistants(): boolean {
    const [has, setHas] = useState(false);
    useEffect(() => {
        GetAgents().then(agents => setHas(Array.isArray(agents))).catch(() => setHas(false));
    }, []);
    return has;
}
