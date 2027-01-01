import { useLayoutEffect, useRef, type FocusEvent, type RefObject } from 'react';

/**
 * Keeps the focus on the current photo's cell, if the list that canvas holds has
 * it. Without this it stays on the cell the keys left, where Space would make
 * that photo the current one again. columns is what else can draw a cell anew.
 */
export function useFocusFollows(canvasRef: RefObject<HTMLElement | null>, currentIndex: number, columns: number) {
    // A cell that is drawn anew takes the focus with it, so whether the list had
    // it is noted when it arrives and leaves, not asked afterwards.
    const hasFocus = useRef(false);
    const focused = useRef({ index: -1, columns: 0 });
    useLayoutEffect(() => {
        const moved = focused.current.index !== currentIndex || focused.current.columns !== columns;
        focused.current = { index: currentIndex, columns };
        const canvas = canvasRef.current;
        if (currentIndex < 0 || !canvas || !hasFocus.current) return;
        const lost = document.activeElement === document.body;
        if (!lost && !(moved && canvas.contains(document.activeElement))) return;
        canvas.querySelector<HTMLElement>(`[data-index="${currentIndex}"]`)?.focus({ preventScroll: true });
    });
    return {
        onFocus: () => { hasFocus.current = true; },
        onBlur: (e: FocusEvent) => {
            const left = e.target;
            queueMicrotask(() => {
                if (left.isConnected && !canvasRef.current?.contains(document.activeElement)) hasFocus.current = false;
            });
        },
    };
}
