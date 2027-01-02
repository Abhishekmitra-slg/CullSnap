import {useEffect, useState} from 'react';
import {GetConnections} from '../../wailsjs/go/app/App';
import type {ConnectedPrograms} from '../backend';

// Shared by the settings and their overview, so that they can't disagree: the
// backend refuses while connecting is switched off, and nothing may then lead
// to it. null until it has answered, and while it refuses.
export function useProgramsOffered(): ConnectedPrograms | null {
    const [programs, setPrograms] = useState<ConnectedPrograms | null>(null);
    useEffect(() => {
        GetConnections().then(all => setPrograms(Array.isArray(all?.programs) ? all : null)).catch(() => setPrograms(null));
    }, []);
    return programs;
}
