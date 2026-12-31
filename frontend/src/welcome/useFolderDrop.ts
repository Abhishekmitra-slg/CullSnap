import { useEffect, useEffectEvent } from 'react';
import { DroppedFolder } from '../../wailsjs/go/app/App';
import { OnFileDrop, OnFileDropOff } from '../../wailsjs/runtime/runtime';
import { newChoice } from '../hooks/latestChoice';

/** Opens the folder that is dropped anywhere on the window. */
export function useFolderDrop(open: (dir: string) => void): void {
    const onDrop = useEffectEvent((paths: string[]) => {
        // A dialog is about the folder that is open, so it keeps it.
        if (document.querySelector('[aria-modal="true"], [data-takes-keys]')) return;
        const stillWanted = newChoice();
        DroppedFolder(paths)
            .then(dir => { if (dir && stillWanted()) open(dir); })
            .catch(e => console.error('[drop] failed to open what was dropped:', e));
    });
    useEffect(() => {
        // false: the whole window takes a drop, not only marked parts of it.
        OnFileDrop((_x, _y, paths) => onDrop(paths), false);
        return OnFileDropOff;
    }, []);
}
