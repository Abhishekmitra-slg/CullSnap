import { useCallback, useEffect, useRef, useState } from 'react';
import { AuthenticateCloudSource, DisconnectCloudSource, GetCloudSources, ListCloudAlbums } from '../../wailsjs/go/app/App';
import type { cloudsource } from '../../wailsjs/go/models';
import { useBackendEvent } from '../hooks/useBackendEvent';

/** The cloud sources, sign-in, and the albums of the chosen one. */
export function useCloud() {
    const [providers, setProviders] = useState<cloudsource.CloudSourceStatus[] | null>(null);
    const [selected, setSelected] = useState('');
    const [albums, setAlbums] = useState<cloudsource.Album[] | null>(null);
    const [connecting, setConnecting] = useState('');
    const [problem, setProblem] = useState('');
    const [permissionDenied, setPermissionDenied] = useState(false);
    // Only the albums asked for last are shown.
    const request = useRef(0);
    // How many choices had been made when the last sign-in started.
    const beforeSignIn = useRef(0);

    const loadProviders = useCallback(() => {
        setProblem('');
        GetCloudSources()
            .then(list => setProviders(list || []))
            .catch(e => {
                console.error('[add] failed to load cloud sources:', e);
                setProblem(`Failed to load cloud sources: ${e}`);
                setProviders([]);
            });
    }, []);
    useEffect(loadProviders, [loadProviders]);

    const browse = (providerID: string) => {
        const mine = ++request.current;
        setSelected(providerID);
        setAlbums(null);
        setProblem('');
        setPermissionDenied(false);
        ListCloudAlbums(providerID)
            .then(list => { if (mine === request.current) setAlbums(list || []); })
            .catch(e => {
                console.error('[add] failed to load albums:', e);
                if (mine !== request.current) return;
                setAlbums([]);
                if (String(e).includes('PERMISSION_DENIED:')) setPermissionDenied(true);
                else setProblem(`Failed to load albums: ${e}`);
            });
    };

    useBackendEvent('cloud-auth-complete', (data: any) => {
        setConnecting('');
        loadProviders();
        const providerID = data?.provider || data?.providerID;
        // Albums chosen since the sign-in started stay.
        if (providerID && request.current === beforeSignIn.current) browse(providerID);
    });

    const connect = (providerID: string) => {
        setConnecting(providerID);
        beforeSignIn.current = request.current;
        setProblem('');
        AuthenticateCloudSource(providerID).catch(e => {
            console.error('[add] sign-in failed:', e);
            setConnecting('');
            setProblem(`Sign-in failed: ${e}`);
        });
    };
    const disconnect = (providerID: string) => {
        setProblem('');
        DisconnectCloudSource(providerID)
            .then(() => {
                if (selected === providerID) {
                    request.current++;
                    setSelected('');
                }
                loadProviders();
            })
            .catch(e => {
                console.error('[add] disconnect failed:', e);
                setProblem(`Disconnect failed: ${e}`);
            });
    };

    return { providers, selected, albums, connecting, problem, permissionDenied, loadProviders, browse, connect, disconnect };
}
