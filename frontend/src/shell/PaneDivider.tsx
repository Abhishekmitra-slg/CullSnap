import { useRef, type KeyboardEvent, type PointerEvent } from 'react';
import styles from './Shell.module.css';

const KEY_STEP = 16;

interface PaneDividerProps {
    /** What is being resized, for screen readers. */
    label: string;
    value: number;
    min: number;
    max: number;
    /** 1 if the pane is left of the divider, -1 if it is right of it. */
    direction: 1 | -1;
    className: string;
    /** Every frame of a drag. Only meant to move things, without a render. */
    onDrag: (width: number) => void;
    /** The end of a drag or a key press. */
    onResize: (width: number) => void;
    onReset: () => void;
}

/** The line between two panes, which can be dragged or moved with the arrow keys. */
export function PaneDivider({ label, value, min, max, direction, className, onDrag, onResize, onReset }: PaneDividerProps) {
    const drag = useRef<{ x: number; from: number; to: number; frame: number } | null>(null);
    const within = (width: number) => Math.round(Math.max(min, Math.min(width, max)));

    const start = (e: PointerEvent<HTMLDivElement>) => {
        if (e.button !== 0) return;
        // Also keeps the focus where it was, so that after a drag the arrow keys
        // still move between photos.
        e.preventDefault();
        e.currentTarget.setPointerCapture?.(e.pointerId);
        drag.current = { x: e.clientX, from: value, to: value, frame: 0 };
    };
    const move = (e: PointerEvent<HTMLDivElement>) => {
        const current = drag.current;
        if (!current) return;
        current.to = within(current.from + direction * (e.clientX - current.x));
        if (!current.frame) {
            current.frame = requestAnimationFrame(() => {
                current.frame = 0;
                onDrag(current.to);
            });
        }
    };
    // Also reached when the capture is lost, such as when another window takes over.
    const end = () => {
        const current = drag.current;
        if (!current) return;
        drag.current = null;
        if (current.frame) cancelAnimationFrame(current.frame);
        if (current.to !== current.from) onResize(current.to);
    };
    const key = (e: KeyboardEvent) => {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
        e.preventDefault();
        // The arrows would also move from photo to photo.
        e.stopPropagation();
        onResize(within(value + direction * (e.key === 'ArrowRight' ? KEY_STEP : -KEY_STEP)));
    };

    // A separator that can be focused is a control: ARIA calls it a window splitter.
    /* eslint-disable jsx-a11y-x/no-noninteractive-element-interactions, jsx-a11y-x/no-noninteractive-tabindex */
    return (
        <div
            role="separator"
            aria-orientation="vertical"
            aria-label={label}
            aria-valuenow={value}
            aria-valuemin={min}
            aria-valuemax={max}
            tabIndex={0}
            className={`${styles.divider} ${className}`}
            onPointerDown={start}
            onPointerMove={move}
            onPointerUp={end}
            onPointerCancel={end}
            onLostPointerCapture={end}
            onDoubleClick={onReset}
            onKeyDown={key}
        />
    );
}
/* eslint-enable jsx-a11y-x/no-noninteractive-element-interactions, jsx-a11y-x/no-noninteractive-tabindex */
