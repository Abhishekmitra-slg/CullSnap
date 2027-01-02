// Asks the backend which photos the ids in the conversation stand for.
import {useCallback, useEffect, useState} from 'react';
import {GetAssistantPhotos} from '../../wailsjs/go/app/App';
import {reportError} from '../errorLog';
import {mediaURL} from '../mediaURL';
import {baseName} from '../paths';
import {photoIDs, type PhotoChip} from './photoChips';
import type {Item} from './types';

const MAX_IDS = 500;

export interface ChipPhoto {
    Path: string;
    ThumbnailPath: string;
}

export function usePhotoChips(
    items: readonly Item[], photos: readonly ChipPhoto[], onPick: ((path: string) => void) | undefined,
    // A new conversation numbers its photos anew.
    conversation: unknown,
): (id: string) => PhotoChip | undefined {
    const [known, setKnown] = useState<{of: unknown; paths: ReadonlyMap<string, string>}>({of: conversation, paths: new Map()});
    const paths = known.of === conversation ? known.paths : undefined;
    const unknown: string[] = [];
    for (const item of items) {
        if (item.kind !== 'text') continue;
        for (const id of photoIDs(item.text)) {
            if (!paths?.has(id) && !unknown.includes(id) && unknown.length < MAX_IDS) unknown.push(id);
        }
    }
    const wanted = unknown.join(' ');

    useEffect(() => {
        if (!wanted) return;
        const ids = wanted.split(' ');
        let stale = false;
        // A word that is still arriving ("p1" of "p12") is asked about too; it
        // costs one call and the chip is redrawn with the next words.
        GetAssistantPhotos(ids).then(found => {
            if (stale || !found) return;
            setKnown(before => {
                const next = new Map(before.of === conversation ? before.paths : undefined);
                ids.forEach((id, i) => next.set(id, found[i] ?? ''));
                return {of: conversation, paths: next};
            });
        }).catch(e => reportError('assistant: photos', e));
        return () => { stale = true; };
    }, [wanted, conversation]);

    return useCallback(id => {
        const path = paths?.get(id);
        const photo = path ? photos.find(p => p.Path === path) : undefined;
        if (!path || !photo || !onPick) return undefined;
        return {name: baseName(path), thumbnail: mediaURL(photo.ThumbnailPath || path), onPick: () => onPick(path)};
    }, [paths, photos, onPick]);
}
