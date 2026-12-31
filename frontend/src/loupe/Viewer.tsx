import { useState, useEffect, useRef, useMemo } from 'react';
import { Check, Eye, EyeOff } from 'lucide-react';
import { model } from '../../wailsjs/go/models';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { useZoom } from '../hooks/useZoom';
import type { Size } from '../zoom';
import { Histogram } from './Histogram';
import { originalURL, REST_MS, usePictures, useRested } from './usePictures';
import { ZoomControls } from './ZoomControls';

/** The smallest room for the photo in which the EXIF card is shown. */
const EXIF_MIN_WIDTH = 480;
const EXIF_MIN_HEIGHT = 456;

interface PhotoEXIF {
    camera: string;
    lens: string;
    iso: string;
    aperture: string;
    shutter: string;
    dateTaken: string;
}

interface FaceDetection {
    bboxX: number;
    bboxY: number;
    bboxW: number;
    bboxH: number;
    eyeSharpness: number;
    expression: number;
    confidence: number;
    clusterId?: number;
}

interface ViewerProps {
    photo: model.Photo | null;
    onTrimChange?: (path: string, start: number, end: number) => void;
    isSelected?: boolean;
    faceDetections?: FaceDetection[];
    aiPanelVisible?: boolean;
    onFaceClick?: (clusterId: number) => void;
    /** With no photo, say nothing: something else already says why. */
    blank?: boolean;
    /** The photos the arrow keys move through, whose pictures are made ready. */
    photos?: model.Photo[];
    /** Whether the card with the photo's details is open. It starts closed, to cover nothing. */
    detailsShown?: boolean;
    onToggleDetails?: () => void;
    /** The size of each photo as far as it is read, upright, by path. */
    sizes?: ReadonlyMap<string, Size>;
}

const NO_PHOTOS: model.Photo[] = [];
const NO_SIZES: ReadonlyMap<string, Size> = new Map();

// Thumbnail width used by ThumbCache for coordinate mapping
const THUMB_WIDTH = 300;

export function Viewer({ photo, onTrimChange, isSelected, faceDetections, aiPanelVisible, onFaceClick, blank, photos = NO_PHOTOS, sizes = NO_SIZES, detailsShown, onToggleDetails }: ViewerProps) {
    const [exif, setExif] = useState<PhotoEXIF | null>(null);
    const [showFaceOverlay, setShowFaceOverlay] = useState(false);
    const [hoveredFace, setHoveredFace] = useState<number | null>(null);
    const videoRef = useRef<HTMLVideoElement>(null);
    const [loadedVideo, setLoadedVideo] = useState({ path: '', duration: 0 });

    // Videos have no EXIF. Depending on the path alone avoids reloading on every trim change.
    const exifPath = photo && !photo.IsVideo ? photo.Path : '';

    useEffect(() => {
        if (!exifPath) {
            setExif(null);
            return;
        }

        let cancelled = false;
        // Not for the photos that a held arrow key passes.
        const rest = setTimeout(() => loadExif(), REST_MS);
        const loadExif = async () => {
            try {
                const { GetPhotoEXIF } = await import('../../wailsjs/go/app/App');
                const data = await GetPhotoEXIF(exifPath);
                if (!cancelled && data) {
                    setExif({
                        camera: data.camera || '—',
                        lens: data.lens || '—',
                        iso: data.iso || '—',
                        aperture: data.aperture || '—',
                        shutter: data.shutter || '—',
                        dateTaken: data.dateTaken || '—',
                    });
                }
            } catch {
                if (!cancelled) setExif(null);
            }
        };
        return () => {
            cancelled = true;
            clearTimeout(rest);
        };
    }, [exifPath]);

    // The address of the file stands for the photo, whichever picture of it is drawn.
    const mediaUrl = photo && !photo.IsVideo ? originalURL(photo) : '';

    // Face boxes are in thumbnail pixels, and the thumbnail is THUMB_WIDTH wide.
    const faceCenters = useMemo(() => (faceDetections ?? []).map(face => ({
        x: (face.bboxX + face.bboxW / 2) / THUMB_WIDTH,
        y: (face.bboxY + face.bboxH / 2) / THUMB_WIDTH,
    })), [faceDetections]);
    const zoom = useZoom(mediaUrl, faceCenters, photo ? sizes.get(photo.Path) : undefined);
    const picture = usePictures({
        photo: photo && !photo.IsVideo ? photo : null,
        photos,
        sized: path => sizes.has(path),
        zoomed: zoom.zoomed,
        edge: zoom.box ? Math.max(zoom.box.width, zoom.box.height) * window.devicePixelRatio : 0,
    });
    // A held arrow key passes photos on which no video is worth opening and nothing worth counting.
    const rested = useRested(photo?.Path ?? '', REST_MS);

    if (!photo) {
        return (
            <div className="viewer-panel">
                <div className="viewer-image-container">
                    {!blank && (
                        <div style={{ color: 'var(--color-text-3)', textAlign: 'center' }}>
                            <svg width="56" height="56" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1" strokeLinecap="round" strokeLinejoin="round" style={{ opacity: 0.3 }}>
                                <rect x="3" y="3" width="18" height="18" rx="2" ry="2" />
                                <circle cx="8.5" cy="8.5" r="1.5" />
                                <polyline points="21 15 16 10 5 21" />
                            </svg>
                            <p style={{ marginTop: 12, fontSize: 'var(--font-13)' }}>Select a photo to view</p>
                        </div>
                    )}
                </div>
            </div>
        );
    }

    const filename = baseName(photo.Path);
    const mbSize = (photo.Size / 1024 / 1024).toFixed(1);

    // Get the effective duration: prefer photo.Duration, fall back to what the <video> element reported.
    const getEffectiveDuration = () => {
        if (photo.Duration > 0) return photo.Duration;
        if (loadedVideo.path === photo.Path && isFinite(loadedVideo.duration)) return loadedVideo.duration;
        return 0;
    };

    const handleSetStart = () => {
        if (videoRef.current && onTrimChange) {
            const currentT = videoRef.current.currentTime;
            const dur = getEffectiveDuration();
            const targetEnd = photo.TrimEnd > 0 ? photo.TrimEnd : dur;
            if (dur > 0 && currentT < targetEnd) {
                onTrimChange(photo.Path, currentT, targetEnd);
            }
        }
    };

    const handleSetEnd = () => {
        if (videoRef.current && onTrimChange) {
            const currentT = videoRef.current.currentTime;
            if (currentT > photo.TrimStart) {
                onTrimChange(photo.Path, photo.TrimStart, currentT);
            }
        }
    };

    const handleSliderChange = (e: React.ChangeEvent<HTMLInputElement>, isStart: boolean) => {
        if (!onTrimChange) return;
        const val = parseFloat(e.target.value);
        const currentStart = photo.TrimStart;
        const dur = getEffectiveDuration();
        const currentEnd = photo.TrimEnd > 0 ? photo.TrimEnd : dur;

        if (isStart) {
            if (val < currentEnd) {
                onTrimChange(photo.Path, val, currentEnd);
                if (videoRef.current) videoRef.current.currentTime = val;
            }
        } else {
            if (val > currentStart) {
                onTrimChange(photo.Path, currentStart, val);
                if (videoRef.current) videoRef.current.currentTime = val;
            }
        }
    };

    // Face box color by sharpness, which is only known for the sharpest face
    const faceBoxColor = (eyeSharpness: number): string => {
        if (eyeSharpness <= 0) return 'var(--color-on-overlay-2)'; // grey, not measured
        if (eyeSharpness >= 0.8) return 'var(--color-on-overlay)'; // sharp: neutral, green means picked
        if (eyeSharpness >= 0.5) return 'var(--color-star-on-overlay)'; // yellow
        return 'var(--color-reject-on-overlay)'; // red
    };

    // Scale face bounding box coords from 300px thumbnail space to the displayed photo.
    // The thumbnail keeps the photo's proportions, so one factor serves both axes.
    const scaleFaceBox = (face: FaceDetection, displayedWidth: number) => {
        const scale = displayedWidth / THUMB_WIDTH;
        return {
            left: face.bboxX * scale,
            top: face.bboxY * scale,
            width: face.bboxW * scale,
            height: face.bboxH * scale,
        };
    };

    // In a small pane the card would lie over the zoom buttons and much of the photo.
    // A size of 0 has not been measured yet.
    const hasRoomForExif = (zoom.view.width === 0 || zoom.view.width >= EXIF_MIN_WIDTH)
        && (zoom.view.height === 0 || zoom.view.height >= EXIF_MIN_HEIGHT);

    const hasFaces = faceDetections && faceDetections.length > 0 && !photo.IsVideo;

    return (
        <div className="viewer-panel" style={{ position: 'relative' }}>
            <div className={`viewer-selected-bar ${isSelected ? 'visible' : ''}`}>
                <Check size={14} />
                Picked
            </div>
            {/* Main media */}
            <div
                ref={zoom.viewRef}
                className="viewer-image-container"
                style={{ position: 'relative' }}
                onWheel={photo.IsVideo ? undefined : zoom.onWheel}
            >
                {photo.isRAW && photo.rawFormat && (
                    <div className="viewer-raw-badge">
                        {photo.rawFormat}{photo.companionPath ? ' + JPG' : ''}
                    </div>
                )}
                {photo.IsVideo ? (
                    <video
                        key={photo.Path}
                        ref={videoRef}
                        src={rested ? mediaURL(photo.Path) : undefined}
                        poster={photo.ThumbnailPath ? mediaURL(photo.ThumbnailPath) : undefined}
                        className="viewer-image" // reuse CSS
                        controls
                        onDurationChange={e => setLoadedVideo({ path: photo.Path, duration: e.currentTarget.duration })}
                        style={{ maxHeight: 'calc(100vh - 120px)' }}
                    />
                ) : (
                    // Until the first photo has loaded its size is unknown, so CSS fits it.
                    <div
                        className={`viewer-photo ${zoom.zoomed ? 'zoomed' : ''} ${zoom.canZoom ? '' : 'whole'}`}
                        style={zoom.box ?? undefined}
                        {...zoom.photoHandlers}
                    >
                        <img
                            // A new element for each photo: a reused one keeps showing the last
                            // photo, under the new one's name and keys, until the new one loads.
                            key={photo.Path}
                            src={picture.url}
                            // Drawn in the same frame as the rest of the change.
                            decoding="sync"
                            alt={filename}
                            className="viewer-image"
                            draggable={false}
                            // The thumbnail's size says nothing about the photo's.
                            onLoad={picture.standIn ? undefined : zoom.onLoad}
                            onError={picture.standIn ? undefined : zoom.onError}
                        />
                        {/* Face bounding box overlay */}
                        {hasFaces && showFaceOverlay && zoom.ready && zoom.box && (
                            <div
                                style={{
                                    position: 'absolute',
                                    top: 0,
                                    left: 0,
                                    width: zoom.box.width,
                                    height: zoom.box.height,
                                    pointerEvents: 'none',
                                }}
                            >
                                {faceDetections!.map((face, idx) => {
                                    const scaled = scaleFaceBox(face, zoom.box!.width);
                                    const color = faceBoxColor(face.eyeSharpness);
                                    const isHovered = hoveredFace === idx;
                                    return (
                                        <div
                                            key={idx}
                                            style={{
                                                position: 'absolute',
                                                left: scaled.left,
                                                top: scaled.top,
                                                width: scaled.width,
                                                height: scaled.height,
                                                border: `2px solid ${color}`,
                                                borderRadius: 3,
                                                boxShadow: isHovered ? `0 0 0 1px ${color}` : undefined,
                                                cursor: face.clusterId != null ? 'pointer' : 'default',
                                                pointerEvents: 'all',
                                                transition: 'box-shadow 0.15s ease',
                                            }}
                                            // A press on a face picks the person, not the zoom.
                                            onPointerDown={e => e.stopPropagation()}
                                            onPointerUp={e => e.stopPropagation()}
                                            onMouseEnter={() => setHoveredFace(idx)}
                                            onMouseLeave={() => setHoveredFace(null)}
                                            onClick={() => {
                                                if (face.clusterId != null && onFaceClick) {
                                                    onFaceClick(face.clusterId);
                                                }
                                            }}
                                        >
                                            {/* Hover label */}
                                            {isHovered && face.eyeSharpness > 0 && (
                                                <div
                                                    style={{
                                                        position: 'absolute',
                                                        bottom: '100%',
                                                        left: 0,
                                                        marginBottom: 4,
                                                        background: 'var(--color-overlay)',
                                                        color: 'var(--color-on-overlay)',
                                                        fontSize: 'var(--font-11)',
                                                        padding: '2px 6px',
                                                        borderRadius: 4,
                                                        whiteSpace: 'nowrap',
                                                        pointerEvents: 'none',
                                                    }}
                                                >
                                                    {Math.round(face.eyeSharpness * 100)}% sharpness
                                                </div>
                                            )}
                                        </div>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                )}
            </div>

            {/* Face overlay toggle — top-left of viewer, only shown when AI panel visible and faces present */}
            {hasFaces && aiPanelVisible && (
                <button
                    onClick={() => setShowFaceOverlay(v => !v)}
                    title={showFaceOverlay ? 'Hide face boxes' : 'Show face boxes'}
                    style={{
                        position: 'absolute',
                        top: 12,
                        left: 12,
                        background: 'var(--color-overlay)',
                        border: '1px solid var(--color-overlay-line)',
                        borderRadius: 6,
                        color: 'var(--color-on-overlay)',
                        width: 32,
                        height: 32,
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        cursor: 'pointer',
                        zIndex: 10,
                        transition: 'background 0.15s ease',
                    }}
                    onMouseEnter={e => (e.currentTarget.style.borderColor = 'var(--color-on-overlay)')}
                    onMouseLeave={e => (e.currentTarget.style.borderColor = 'var(--color-overlay-line)')}
                >
                    {showFaceOverlay ? <Eye size={16} /> : <EyeOff size={16} />}
                </button>
            )}

            {!photo.IsVideo && (
                <ZoomControls
                    actualSize={zoom.zoomed}
                    canZoom={zoom.canZoom}
                    previewSize={photo.isRAW && zoom.ready ? zoom.natural : null}
                    // 100% is of a smaller picture, stretched, until the file has loaded.
                    notFullSize={zoom.zoomed && picture.url !== mediaUrl}
                    hasFaces={faceCenters.length > 0}
                    onFit={zoom.fit}
                    onActualSize={() => zoom.zoomTo()}
                    onNextFace={zoom.nextFace}
                />
            )}

            {/* Video Trimmer UI - Docked at bottom when viewing video */}
            {photo.IsVideo && (
                <div className="video-trim-panel glass-panel" style={{ position: 'absolute', bottom: 20, left: '50%', transform: 'translateX(-50%)', padding: '12px 20px', borderRadius: 12, display: 'flex', flexDirection: 'column', gap: 12, width: '400px', maxWidth: '90%' }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <span style={{ fontSize: 'var(--font-12)', color: 'var(--color-text-2)' }}>Trim Export</span>
                        <div style={{ display: 'flex', gap: 8 }}>
                            <button className="btn outline" style={{ padding: '4px 10px', fontSize: 'var(--font-12)' }} onClick={handleSetStart}>
                                Set Start
                            </button>
                            <button className="btn outline" style={{ padding: '4px 10px', fontSize: 'var(--font-12)' }} onClick={handleSetEnd}>
                                Set End
                            </button>
                        </div>
                    </div>

                    {/* Dual slider trick using two range inputs overlayed */}
                    {(() => {
                        const dur = getEffectiveDuration();
                        const effectiveEnd = photo.TrimEnd > 0 ? photo.TrimEnd : dur;
                        return (
                            <>
                                <div style={{ position: 'relative', height: 24, display: 'flex', alignItems: 'center', margin: '4px 0' }}>
                                    {/* Background track */}
                                    <div style={{ position: 'absolute', width: '100%', height: 4, background: 'var(--color-line)', borderRadius: 2 }} />

                                    {/* Selected range highlight */}
                                    {dur > 0 && (
                                        <div style={{
                                            position: 'absolute',
                                            height: 4,
                                            background: 'var(--color-primary)',
                                            borderRadius: 2,
                                            left: `${(photo.TrimStart / dur) * 100}%`,
                                            width: `${(effectiveEnd - photo.TrimStart) / dur * 100}%`
                                        }} />
                                    )}

                                    {/* Start Thumb */}
                                    <input
                                        type="range"
                                        min={0}
                                        max={dur || 1}
                                        disabled={!dur}
                                        step={0.1}
                                        value={photo.TrimStart}
                                        onChange={(e) => handleSliderChange(e, true)}
                                        style={{ position: 'absolute', width: '100%', background: 'transparent', zIndex: 2 }}
                                        className="trim-slider"
                                    />

                                    {/* End Thumb */}
                                    <input
                                        type="range"
                                        min={0}
                                        max={dur || 1}
                                        disabled={!dur}
                                        step={0.1}
                                        value={effectiveEnd}
                                        onChange={(e) => handleSliderChange(e, false)}
                                        style={{ position: 'absolute', width: '100%', background: 'transparent', zIndex: 3 }}
                                        className="trim-slider end-slider"
                                    />
                                </div>

                                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 'var(--font-11)', color: 'var(--color-text-3)' }}>
                                    <span>Start: {photo.TrimStart.toFixed(1)}s</span>
                                    <span>End: {effectiveEnd.toFixed(1)}s</span>
                                </div>
                            </>
                        );
                    })()}
                </div>
            )}

            {/* Filename overlay — top right */}
            <div className="viewer-info-overlay glass-panel">
                <div style={{ fontWeight: 600, color: 'var(--color-text)', wordBreak: 'break-all', fontSize: 'var(--font-13)' }}>
                    {filename}
                </div>
                <div style={{ color: 'var(--color-text-2)', fontSize: 'var(--font-12)' }}>{mbSize} MB</div>
            </div>

            {/* The card would hide part of a zoomed photo. */}
            {exif && !photo.IsVideo && !zoom.zoomed && hasRoomForExif && (
                <button
                    type="button"
                    className="viewer-details-toggle"
                    aria-expanded={!!detailsShown}
                    title={detailsShown ? 'Hide the photo details' : 'Show the photo details'}
                    onClick={onToggleDetails}
                >
                    Info
                </button>
            )}
            {detailsShown && exif && !photo.IsVideo && !zoom.zoomed && hasRoomForExif && (
                <div className="exif-panel">
                    <div className="exif-panel-title">EXIF metadata</div>
                    {rested && <Histogram path={photo.Path} raw={!!photo.isRAW} />}
                    <div className="exif-grid">
                        <ExifRow label="Camera" value={exif.camera} />
                        <ExifRow label="Lens" value={exif.lens} />
                        <ExifRow label="ISO" value={exif.iso} />
                        <ExifRow label="Aperture" value={exif.aperture} />
                        <ExifRow label="Shutter" value={exif.shutter} />
                        <ExifRow label="Date Taken" value={exif.dateTaken} />
                    </div>
                </div>
            )}
        </div>
    );
}

function ExifRow({ label, value }: { label: string; value: string }) {
    return (
        <div className="exif-item">
            <span className="exif-label">{label}</span>
            <span className="exif-value">{value}</span>
        </div>
    );
}
