import { app, model } from '../../wailsjs/go/models';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';

interface DuplicateReviewModalProps {
    groups: app.DuplicateGroup[];
    selectedPaths: Set<string>;
    ratings: Record<string, number>;
    note: string;
    onConfirm: () => void;
    onCancel: () => void;
}

function ReviewFile({ file, keep, selected, rating }: { file: model.Photo; keep: boolean; selected: boolean; rating: number }) {
    const src = mediaURL(file.ThumbnailPath || file.Path);
    const name = baseName(file.Path);
    return (
        <figure className={`duplicate-review-photo ${keep ? 'keep' : ''}`} title={file.Path}>
            <img src={src} alt={name} loading="lazy" decoding="async" />
            <figcaption>
                <strong>{keep ? 'Keep' : 'Move'}</strong> {name}
                {(selected || rating > 0) && (
                    <div className="duplicate-review-mark">
                        {[selected && 'Selected', rating > 0 && `${rating}★`].filter(Boolean).join(' · ')}
                    </div>
                )}
            </figcaption>
        </figure>
    );
}

// Names the formats of a shot, such as "RAW + JPEG".
function shotFormats(shot: app.DuplicateShot) {
    const formats: string[] = shot.files.map(f => f.isRAW ? 'RAW' : /\.hei[cf]$/i.test(f.Path) ? 'HEIC' : 'JPEG');
    return ['RAW', 'JPEG', 'HEIC'].filter(format => formats.includes(format)).join(' + ');
}

// The video of a Live Photo comes with the edit files, but is not one of them.
const isVideo = (path: string) => /\.mov$/i.test(path);

// Lists the files that go wherever their photo goes and have no picture to show.
function sidecarNote(label: string, paths: string[], keep: boolean) {
    return paths.length > 0 && (
        <div className="duplicate-review-shot-note">
            <strong>{keep ? 'Keep' : 'Move'}</strong> {label}: {paths.map(baseName).join(', ')}
        </div>
    );
}

// An in-app dialog, because window.confirm() does nothing in the macOS webview.
export function DuplicateReviewModal({ groups, selectedPaths, ratings, note, onConfirm, onCancel }: DuplicateReviewModalProps) {
    const shots = groups.flatMap(g => g.duplicates);
    const fileCount = shots.reduce((total, shot) => total + shot.files.length + shot.sidecars.length, 0);
    const label = `${shots.length} duplicate${shots.length !== 1 ? 's' : ''}`;
    // A Live Photo's video can be marked on its own, so every file that moves counts.
    const markedCount = shots.filter(shot =>
        [...shot.files.map(f => f.Path), ...shot.sidecars].some(path => selectedPaths.has(path) || (ratings[path] || 0) > 0)
    ).length;

    // All files of a shot are shown, so that a RAW with a different picture stands out.
    const reviewShot = (shot: app.DuplicateShot, keep: boolean) => (
        <div key={shot.files[0].Path} className={`duplicate-review-shot ${shot.files.length > 1 ? 'pair' : ''}`}>
            {shot.files.length > 1 && <div className="duplicate-review-shot-note">{shotFormats(shot)}, stay together</div>}
            {shot.files.map(f => (
                <ReviewFile key={f.Path} file={f} keep={keep} selected={selectedPaths.has(f.Path)} rating={ratings[f.Path] || 0} />
            ))}
            {sidecarNote('edits', shot.sidecars.filter(path => !isVideo(path)), keep)}
            {sidecarNote('Live Photo video', shot.sidecars.filter(isVideo), keep)}
        </div>
    );

    return (
        <div className="modal-overlay">
            <div className="modal-content duplicate-review" role="dialog" aria-modal="true" aria-labelledby="duplicate-review-title">
                <h2 id="duplicate-review-title" style={{ margin: 0 }}>Move {label}{fileCount > shots.length ? ` (${fileCount} files)` : ''}?</h2>
                <p style={{ color: 'var(--text-secondary)', margin: '8px 0 0' }}>
                    Nothing has moved yet. The photos marked Move go to a "duplicates" folder next to the originals. You can undo this afterwards.
                    {note && ` ${note}`}
                </p>
                {markedCount > 0 && (
                    <p className="duplicate-review-warning" role="alert">
                        {markedCount} of the photos to move {markedCount !== 1 ? 'are' : 'is'} selected or starred by you.
                    </p>
                )}
                <div className="duplicate-review-groups">
                    {groups.map(group => (
                        <div key={group.keep.files[0].Path} className="duplicate-review-group">
                            {reviewShot(group.keep, true)}
                            {group.duplicates.map(shot => reviewShot(shot, false))}
                        </div>
                    ))}
                </div>
                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                    <button className="btn" onClick={onCancel} autoFocus>Cancel</button>
                    <button className="btn btn-gradient" onClick={onConfirm}>Move {label}</button>
                </div>
            </div>
        </div>
    );
}
