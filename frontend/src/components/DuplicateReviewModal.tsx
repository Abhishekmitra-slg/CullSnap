import { app, model } from '../../wailsjs/go/models';

interface DuplicateReviewModalProps {
    groups: app.DuplicateGroup[];
    onConfirm: () => void;
    onCancel: () => void;
}

function ReviewPhoto({ photo, keep }: { photo: model.Photo; keep: boolean }) {
    const src = `http://localhost:34342/wails-media?path=${encodeURIComponent(photo.ThumbnailPath || photo.Path)}`;
    const name = photo.Path.split(/[\\/]/).pop();
    return (
        <figure className={`duplicate-review-photo ${keep ? 'keep' : ''}`} title={photo.Path}>
            <img src={src} alt={name} loading="lazy" decoding="async" />
            <figcaption><strong>{keep ? 'Keep' : 'Move'}</strong> {name}</figcaption>
        </figure>
    );
}

// An in-app dialog, because window.confirm() does nothing in the macOS webview.
export function DuplicateReviewModal({ groups, onConfirm, onCancel }: DuplicateReviewModalProps) {
    const count = groups.reduce((total, g) => total + g.duplicates.length, 0);
    const label = `${count} duplicate${count !== 1 ? 's' : ''}`;
    return (
        <div className="modal-overlay">
            <div className="modal-content duplicate-review" role="dialog" aria-modal="true" aria-labelledby="duplicate-review-title">
                <h2 id="duplicate-review-title" style={{ margin: 0 }}>Move {label}?</h2>
                <p style={{ color: 'var(--text-secondary)', margin: '8px 0 0' }}>
                    Nothing has moved yet. The photos marked Move go to a "duplicates" folder next to the originals. You can undo this afterwards.
                </p>
                <div className="duplicate-review-groups">
                    {groups.map(group => (
                        <div key={group.keep.Path} className="duplicate-review-group">
                            <ReviewPhoto photo={group.keep} keep />
                            {group.duplicates.map(p => <ReviewPhoto key={p.Path} photo={p} keep={false} />)}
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
