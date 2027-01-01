import {useState} from 'react';
import {AgreeToAIProvider, GetAIConsent} from '../../wailsjs/go/app/App';
import type {app} from '../../wailsjs/go/models';
import {reportError} from '../errorLog';
import {messageOf} from '../settings/useSettings';
import {ProviderConsent} from './ConsentSheet';

/** What sending to a provider means, with the open photo as the sample if it can be one. */
export async function loadConsent(id: string, photoPath: string): Promise<app.AIConsentRequest> {
    try {
        return await GetAIConsent(id, photoPath);
    } catch (e) {
        if (!photoPath) throw e;
        // The open photo can't be the sample. The text stands without one.
        reportError('cloudai: consent sample', e);
        return GetAIConsent(id, '');
    }
}

/**
 * Asks for the agreement to send to a provider. ask opens the sheet, with the open
 * photo as the sample; sheet is what to render.
 */
export function useConsent(photoPath: string, onAgreed: () => Promise<void>, onProblem: (message: string) => void) {
    const [asked, setAsked] = useState<{id: string; request: app.AIConsentRequest} | null>(null);
    const ask = async (id: string) => {
        try {
            setAsked({id, request: await loadConsent(id, photoPath)});
        } catch (e) {
            reportError('cloudai: consent', e);
            onProblem(messageOf(e));
        }
    };
    const sheet = asked && (
        <ProviderConsent
            request={asked.request}
            onCancel={() => setAsked(null)}
            onAgree={async () => {
                await AgreeToAIProvider(asked.id, asked.request.version, asked.request.host);
                setAsked(null);
                await onAgreed();
            }}
        />
    );
    return {ask, sheet};
}
