import type { Size } from '../zoom';

interface ZoomControlsProps {
    actualSize: boolean;
    // The size of a RAW file's embedded preview, or null for other photos.
    previewSize: Size | null;
    hasFaces: boolean;
    onFit: () => void;
    onActualSize: () => void;
    onNextFace: () => void;
}

// ZoomControls gives the mouse what the Z and F keys do. It also says when a RAW
// file's 100% view is of the camera's preview, whose focus can be judged only as far
// as the preview's own resolution goes.
export function ZoomControls({ actualSize, previewSize, hasFaces, onFit, onActualSize, onNextFace }: ZoomControlsProps) {
    return (
        <div className="viewer-zoom-controls">
            <button type="button" aria-pressed={!actualSize} title="Fit to window (Z)" onClick={onFit}>
                Fit
            </button>
            <button type="button" aria-pressed={actualSize} title="Actual pixels (Z)" onClick={onActualSize}>
                100%
            </button>
            {hasFaces && (
                <button type="button" title="Zoom to the next face (F)" onClick={onNextFace}>
                    Next face
                </button>
            )}
            {actualSize && previewSize && (
                <span className="viewer-zoom-note" role="status">
                    RAW preview, {previewSize.width} × {previewSize.height}
                </span>
            )}
        </div>
    );
}
