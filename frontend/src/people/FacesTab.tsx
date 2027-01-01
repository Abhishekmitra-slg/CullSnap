import { Users } from 'lucide-react';
import type { app } from '../../wailsjs/go/models';
import { mediaURL } from '../mediaURL';
import { Button } from '../ui/Button/Button';
import { useFaceCrops } from './useFaceCrops';
import styles from './FacesTab.module.css';

export interface FacesTabProps {
    /** The current photo, or ''. */
    path: string;
    isRAW?: boolean;
    isVideo?: boolean;
    /** Whether the tab is on screen. Nothing is loaded for one that is not. */
    open: boolean;
    revision: string;
    /** Whether the photo has been analyzed. */
    analyzed: boolean;
    /** The name of each person by id, hidden ones included. */
    names: ReadonlyMap<number, string>;
    /** Shows the large photo at 100% on a face. */
    onShowFace: (face: app.PhotoFace) => void;
    onShowPeople: () => void;
}

/** The AI's opinion on a face's eyes, in words. */
const EYES: Record<string, string> = { closed: 'Eyes may be closed', unsure: 'Eyes: unsure' };

/** The faces of the current photo at 100%, each with a name, to judge sharp eyes. */
export function FacesTab(props: FacesTabProps) {
    const { path, open, revision, isRAW, isVideo, analyzed, names, onShowFace, onShowPeople } = props;
    const { faces, failed } = useFaceCrops(open && !isVideo ? path : '', revision);

    let said = '';
    if (!path) said = 'No photo selected';
    else if (isVideo) said = 'Videos are not searched for faces.';
    else if (failed) said = 'The faces of this photo could not be shown.';
    else if (faces?.length === 0) said = analyzed ? 'No faces to show in this photo.' : 'Not analyzed';

    return (
        <div className={styles.faces}>
            <Button size="small" icon={<Users size={14} strokeWidth={1.5} />} onClick={onShowPeople}>All people</Button>
            {said && <p className={styles.quiet}>{said}</p>}
            {!said && faces && (
                <>
                    {isRAW && <p className={styles.quiet}>From the preview in the file</p>}
                    <ul>
                        {faces.map(face => {
                            const name = names.get(face.clusterId) ?? 'Unnamed face';
                            return (
                                <li key={face.picture}>
                                    <button type="button" aria-label={`Show ${name} at 100%${EYES[face.eyes] ? `. ${EYES[face.eyes]}` : ''}`} onClick={() => onShowFace(face)}>
                                        <img
                                            src={mediaURL(face.picture)}
                                            alt=""
                                            // One pixel of the photo on one pixel of the screen.
                                            onLoad={e => { e.currentTarget.style.width = `${e.currentTarget.naturalWidth / window.devicePixelRatio}px`; }}
                                        />
                                    </button>
                                    <span>{name}</span>
                                    {EYES[face.eyes] && <span className={styles.quiet}>{EYES[face.eyes]}</span>}
                                </li>
                            );
                        })}
                    </ul>
                </>
            )}
        </div>
    );
}
