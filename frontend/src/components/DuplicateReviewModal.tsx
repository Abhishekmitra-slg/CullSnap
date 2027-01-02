import { useRef } from 'react';
import type {DuplicateShot, Photo} from '../backend';
import type { MovePlan } from '../hooks/useDuplicates';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import styles from './DuplicateReviewModal.module.css';

interface DuplicateReviewModalProps {
    groups: MovePlan[];
    /** Rejected photos of the groups, which this move leaves where they are. */
    rejected: number;
    selectedPaths: Set<string>;
    ratings: Record<string, number>;
    note: string;
    onConfirm: () => void;
    onCancel: () => void;
    /** The assistant whose request opened this. */
    askedBy?: string;
}

function ReviewFile({ file, keep, selected, rating }: { file: Photo; keep: boolean; selected: boolean; rating: number }) {
    const src = mediaURL(file.ThumbnailPath || file.Path);
    const name = baseName(file.Path);
    return (
        <figure className={`${styles.photo} ${keep ? styles.keep : ''}`} title={file.Path}>
            <img src={src} alt={name} loading="lazy" decoding="async" />
            <figcaption>
                <strong>{keep ? 'Keep' : 'Move'}</strong> {name}
                {(selected || rating > 0) && (
                    <div className={styles.mark}>
                        {[selected && 'Picked', rating > 0 && `${rating}★`].filter(Boolean).join(' · ')}
                    </div>
                )}
            </figcaption>
        </figure>
    );
}

// Names the formats of a shot, such as "RAW + JPEG".
function shotFormats(shot: DuplicateShot) {
    const formats: string[] = shot.files.map(f => f.isRAW ? 'RAW' : /\.hei[cf]$/i.test(f.Path) ? 'HEIC' : 'JPEG');
    return ['RAW', 'JPEG', 'HEIC'].filter(format => formats.includes(format)).join(' + ');
}

// The video of a Live Photo comes with the edit files, but is not one of them.
const isVideo = (path: string) => /\.mov$/i.test(path);

// Lists the files that go wherever their photo goes and have no picture to show.
function sidecarNote(label: string, paths: string[], keep: boolean) {
    return paths.length > 0 && (
        <div className={styles.note}>
            <strong>{keep ? 'Keep' : 'Move'}</strong> {label}: {paths.map(baseName).join(', ')}
        </div>
    );
}

// An in-app dialog, because window.confirm() does nothing in the macOS webview.
export function DuplicateReviewModal({ groups, rejected, selectedPaths, ratings, note, onConfirm, onCancel, askedBy }: DuplicateReviewModalProps) {
    const shots = groups.flatMap(g => g.move);
    const fileCount = shots.reduce((total, shot) => total + shot.files.length + shot.sidecars.length, 0);
    const label = `${shots.length} similar ${shots.length !== 1 ? 'shots' : 'shot'}`;
    const cancel = useRef<HTMLButtonElement>(null);
    // A Live Photo's video can be marked on its own, so every file that moves counts.
    const markedCount = shots.filter(shot =>
        [...shot.files.map(f => f.Path), ...shot.sidecars].some(path => selectedPaths.has(path) || (ratings[path] || 0) > 0)
    ).length;

    // All files of a shot are shown, so that a RAW with a different picture stands out.
    const reviewShot = (shot: DuplicateShot, keep: boolean) => (
        <div key={shot.files[0].Path} className={`${styles.shot} ${shot.files.length > 1 ? styles.pair : ''}`}>
            {shot.files.length > 1 && <div className={styles.note}>{shotFormats(shot)}, stay together</div>}
            {shot.files.map(f => (
                <ReviewFile key={f.Path} file={f} keep={keep} selected={selectedPaths.has(f.Path)} rating={ratings[f.Path] || 0} />
            ))}
            {sidecarNote('edits', shot.sidecars.filter(path => !isVideo(path)), keep)}
            {sidecarNote('Live Photo video', shot.sidecars.filter(isVideo), keep)}
        </div>
    );

    return (
        <Dialog
            askedBy={askedBy}
            guide="similar"
            size="large"
            title={`Move ${label}${fileCount > shots.length ? ` (${fileCount} files)` : ''}?`}
            description={
                <span className={styles.summary}>
                    Nothing has moved yet. The photos marked Move go to a "duplicates" folder next to the originals. You can undo this afterwards.
                    {rejected > 0 && ` ${rejected} rejected ${rejected === 1 ? 'photo is' : 'photos are'} not moved here, and ${rejected === 1 ? 'goes' : 'go'} to "CullSnap Rejects" when you move the rejects.`}
                    {note && ` ${note}`}
                </span>
            }
            // Only the two buttons answer.
            dismissible={false}
            onClose={onCancel}
            initialFocus={cancel}
            footer={
                <>
                    <Button ref={cancel} onClick={onCancel}>Cancel</Button>
                    <Button kind="primary" onClick={onConfirm}>Move {label}</Button>
                </>
            }
        >
            {markedCount > 0 && (
                <p className={styles.warning} role="alert">
                    {markedCount} of the photos to move {markedCount !== 1 ? 'are' : 'is'} picked or starred by you.
                </p>
            )}
            <div>
                {groups.map(group => (
                    <div key={group.move[0].files[0].Path} className={styles.group}>
                        {group.stays.map(shot => reviewShot(shot, true))}
                        {group.move.map(shot => reviewShot(shot, false))}
                    </div>
                ))}
            </div>
        </Dialog>
    );
}
