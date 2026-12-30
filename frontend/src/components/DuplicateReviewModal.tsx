import { app, model } from '../../wailsjs/go/models';

interface DuplicateReviewModalProps {
    groups: app.DuplicateGroup[];
    selectedPaths: Set<string>;
    ratings: Record<string, number>;
    onConfirm: () => void;
    onCancel: () => void;
}

function ReviewPhoto({ photo, keep, selected, rating }: { photo: model.Photo; keep: boolean; selected: boolean; rating: number }) {
    const src = `http://localhost:34342/wails-media?path=${encodeURIComponent(photo.ThumbnailPath || photo.Path)}`;
    const name = photo.Path.split(/[\\/]/).pop();
    return (
        <figure className={`duplicate-review-photo ${keep ? 'keep' : ''}`} title={photo.Path}>
            <img src={src} alt={name} loading="lazy" decoding="async" />
            <figcaption><strong>{keep ? 'Keep' : 'Move'}</strong> {name}
                {(selected || rating > 0) && (
                    <div className="duplicate-review-mark">
                        {[selected && 'Selected', rating > 0 && `${rating}★`].filter(Boolean).join(' · ')}
                    </div>
                )}
            </figcaption>
        </figure>
    );
}

// An in-app dialog, because window.confirm() does nothing in the macOS webview.
export function DuplicateReviewModal({ groups, selectedPaths, ratings, onConfirm, onCancel }: DuplicateReviewModalProps) {
    const count = groups.reduce((total, g) => total + g.duplicates.length, 0);
    const label = `${count} duplicate${count !== 1 ? 's' : ''}`;
    const isMarked = (p: model.Photo) => selectedPaths.has(p.Path) || (ratings[p.Path] || 0) > 0;
    const markedCount = groups.flatMap(g => g.duplicates).filter(isMarked).length;
    const reviewPhoto = (p: model.Photo, keep: boolean) => (
        <ReviewPhoto key={p.Path} photo={p} keep={keep} selected={selectedPaths.has(p.Path)} rating={ratings[p.Path] || 0} />
    );
    return (
        <div className="modal-overlay">
            <div className="modal-content duplicate-review" role="dialog" aria-modal="true" aria-labelledby="duplicate-review-title">
                <h2 id="duplicate-review-title" style={{ margin: 0 }}>Move {label}?</h2>
                <p style={{ color: 'var(--text-secondary)', margin: '8px 0 0' }}>
                    Nothing has moved yet. The photos marked Move go to a "duplicates" folder next to the originals. You can undo this afterwards.
                </p>
                {markedCount > 0 && (
                    <p className="duplicate-review-warning" role="alert">
                        {markedCount} of the photos to move {markedCount !== 1 ? 'are' : 'is'} selected or starred by you.
                    </p>
                )}
                <div className="duplicate-review-groups">
                    {groups.map(group => (
                        <div key={group.keep.Path} className="duplicate-review-group">
                            {reviewPhoto(group.keep, true)}
                            {group.duplicates.map(p => reviewPhoto(p, false))}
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
