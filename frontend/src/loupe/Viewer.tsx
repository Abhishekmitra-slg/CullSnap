import { useState, useEffect, useRef, useMemo, type CSSProperties } from 'react';
import { Check, Eye, EyeOff } from 'lucide-react';
import { model } from '../../wailsjs/go/models';
import { mediaURL } from '../mediaURL';
import { baseName } from '../paths';
import { useZoom } from '../hooks/useZoom';
import type { Size } from '../zoom';
import { originalURL, REST_MS, usePictures, useRested } from './usePictures';
import { ZoomControls } from './ZoomControls';
import styles from './Viewer.module.css';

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

/** A face to show at 100%. */
export interface FaceRequest {
    path: string;
    x: number;
    y: number;
}

interface ViewerProps {
    goTo?: FaceRequest | null;
    /** Called once the face of goTo is shown, so that it is not shown again. */
    onWent?: () => void;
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
    /** The size of each photo as far as it is read, upright, by path. */
    sizes?: ReadonlyMap<string, Size>;
}

const NO_PHOTOS: model.Photo[] = [];
const NO_SIZES: ReadonlyMap<string, Size> = new Map();

// Thumbnail width used by ThumbCache for coordinate mapping
const THUMB_WIDTH = 300;

export function Viewer({ photo, onTrimChange, isSelected, faceDetections, aiPanelVisible, onFaceClick, blank, photos = NO_PHOTOS, sizes = NO_SIZES, goTo, onWent }: ViewerProps) {
    const [showFaceOverlay, setShowFaceOverlay] = useState(false);
    // Named with its photo, so that no label shows on the next photo's faces.
    const [hoveredFace, setHoveredFace] = useState<{ path: string; face: number } | null>(null);
    // A press focuses a face too, and must not move the zoom.
    const pressed = useRef(false);
    const videoRef = useRef<HTMLVideoElement>(null);
    const [loadedVideo, setLoadedVideo] = useState({ path: '', duration: 0 });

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
    const { ready, zoomToFace } = zoom;
    const path = photo?.Path;
    useEffect(() => {
        if (!goTo || goTo.path !== path || !ready) return;
        zoomToFace(goTo);
        onWent?.();
    }, [goTo, path, ready, zoomToFace, onWent]);
    // A held arrow key passes photos on which no video is worth opening.
    const rested = useRested(photo?.Path ?? '', REST_MS);

    if (!photo) {
        return (
            <div className="viewer-panel">
                <div className="viewer-image-container">
                    {!blank && (
                        <div className={styles.blank}>
                            <svg width="56" height="56" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1" strokeLinecap="round" strokeLinejoin="round" className={styles.blankIcon}>
                                <rect x="3" y="3" width="18" height="18" rx="2" ry="2" />
                                <circle cx="8.5" cy="8.5" r="1.5" />
                                <polyline points="21 15 16 10 5 21" />
                            </svg>
                            <p className={styles.blankText}>Select a photo to view</p>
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

    const hasFaces = faceDetections && faceDetections.length > 0 && !photo.IsVideo;

    return (
        <div className={`viewer-panel ${styles.relative}`}>
            <div className={`viewer-selected-bar ${isSelected ? 'visible' : ''}`}>
                <Check size={14} />
                Picked
            </div>
            {/* Main media */}
            <div
                ref={zoom.viewRef}
                className={`viewer-image-container ${styles.relative}`}
                onWheel={photo.IsVideo ? undefined : zoom.onWheel}
                // The zoom places the photo itself. A web view that scrolls to a focused
                // face would move it away from where the zoom takes it to be.
                onScroll={e => {
                    e.currentTarget.scrollLeft = 0;
                    e.currentTarget.scrollTop = 0;
                }}
            >
                {photo.isRAW && photo.rawFormat && (
                    <div className="viewer-raw-badge">
                        {photo.rawFormat}{photo.companionPath ? ' + JPG' : ''}
                    </div>
                )}
                {photo.IsVideo ? (
                    // The person's own clips come without captions.
                    // eslint-disable-next-line jsx-a11y-x/media-has-caption
                    <video
                        key={photo.Path}
                        ref={videoRef}
                        src={rested ? mediaURL(photo.Path) : undefined}
                        poster={photo.ThumbnailPath ? mediaURL(photo.ThumbnailPath) : undefined}
                        className={`viewer-image ${styles.video}`}
                        controls
                        onDurationChange={e => setLoadedVideo({ path: photo.Path, duration: e.currentTarget.duration })}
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
                            <div className={styles.faces} style={{ width: zoom.box.width, height: zoom.box.height }}>
                                {faceDetections!.map((face, idx) => {
                                    const scaled = scaleFaceBox(face, zoom.box!.width);
                                    const color = faceBoxColor(face.eyeSharpness);
                                    const isHovered = hoveredFace?.path === photo.Path && hoveredFace.face === idx;
                                    const person = face.clusterId != null;
                                    const sharpness = face.eyeSharpness > 0 ? `${Math.round(face.eyeSharpness * 100)}% sharpness` : '';
                                    return (
                                        <button
                                            key={idx}
                                            type="button"
                                            className={`${styles.face} ${person ? styles.person : ''}`}
                                            aria-label={[person ? 'Show this person' : 'Face', sharpness].filter(Boolean).join(', ')}
                                            style={{ ...scaled, '--face': color } as CSSProperties}
                                            // A press on a face picks the person, not the zoom.
                                            onPointerDown={e => { pressed.current = true; e.stopPropagation(); }}
                                            onPointerUp={e => { pressed.current = false; e.stopPropagation(); }}
                                            onMouseEnter={() => setHoveredFace({ path: photo.Path, face: idx })}
                                            onMouseLeave={() => setHoveredFace(null)}
                                            onFocus={() => {
                                                setHoveredFace({ path: photo.Path, face: idx });
                                                // At 100% the face may be outside the view, so go to it, as F does.
                                                if (zoom.zoomed && !pressed.current) zoomToFace(faceCenters[idx]);
                                            }}
                                            onBlur={() => { pressed.current = false; setHoveredFace(null); }}
                                            onClick={() => {
                                                if (face.clusterId != null && onFaceClick) {
                                                    onFaceClick(face.clusterId);
                                                }
                                            }}
                                        >
                                            {isHovered && sharpness && <span className={styles.faceLabel}>{sharpness}</span>}
                                        </button>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                )}
            </div>

            {/* Face overlay toggle — top-left of viewer, only shown when the inspector is open and faces are present */}
            {hasFaces && aiPanelVisible && (
                <button
                    type="button"
                    className={styles.facesToggle}
                    onClick={() => setShowFaceOverlay(v => !v)}
                    title={showFaceOverlay ? 'Hide face boxes' : 'Show face boxes'}
                    aria-label="Face boxes"
                    aria-pressed={showFaceOverlay}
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
                <div className={`video-trim-panel glass-panel ${styles.trim}`}>
                    <div className={styles.trimHead}>
                        <span className={styles.trimTitle}>Trim Export</span>
                        <div className={styles.trimButtons}>
                            <button className={`btn outline ${styles.trimButton}`} onClick={handleSetStart}>
                                Set Start
                            </button>
                            <button className={`btn outline ${styles.trimButton}`} onClick={handleSetEnd}>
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
                                <div className={styles.range}>
                                    {/* Background track */}
                                    <div className={styles.track} />

                                    {/* Selected range highlight */}
                                    {dur > 0 && (
                                        <div className={styles.chosen} style={{
                                            left: `${(photo.TrimStart / dur) * 100}%`,
                                            width: `${(effectiveEnd - photo.TrimStart) / dur * 100}%`,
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
                                        aria-label="Trim start"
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
                                        aria-label="Trim end"
                                        className="trim-slider end-slider"
                                    />
                                </div>

                                <div className={styles.times}>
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
                <div className={styles.name}>
                    {filename}
                </div>
                <div className={styles.size}>{mbSize} MB</div>
            </div>

        </div>
    );
}
