import { useEffect, useState } from 'react';
import { CloseKeysHint, ShouldShowKeysHint } from '../../wailsjs/go/app/App';

/** Whether the line with the main keys is still wanted. */
export function useKeysHint() {
    const [shown, setShown] = useState(false);
    useEffect(() => {
        ShouldShowKeysHint()
            .then(show => setShown(show === true))
            .catch(e => console.error('[keys] failed to read whether to show the keys:', e));
    }, []);
    const close = () => {
        setShown(false);
        CloseKeysHint().catch(e => console.error('[keys] failed to remember that the keys were closed:', e));
    };
    return { shown, close };
}
