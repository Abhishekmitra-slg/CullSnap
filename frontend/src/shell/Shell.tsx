import { useRef, type CSSProperties, type ReactNode } from 'react';
import { isMac } from '../platform';
import { fitPanes, Layout, Pane, paneRange } from './layout';
import { PaneDivider } from './PaneDivider';
import { useWindowWidth } from './useWindowWidth';
import styles from './Shell.module.css';

/** Sent when a drag of a divider has ended, for those who skip their measuring during one. */
export const PANES_SETTLED = 'panes-settled';

interface ShellProps {
    layout: Layout;
    onResize: (pane: Pane, width: number | null) => void;
    toolbar: ReactNode;
    sidebar: ReactNode;
    grid: ReactNode;
    /** Left out in view Grid, where the grid fills the middle. */
    photo: ReactNode;
    inspector: ReactNode;
    /** A view in place of the grid and the photo, which keep what was in them. */
    page?: ReactNode;
}

/** Places the panes of the window. It knows nothing about what is in them. */
export function Shell({ layout, onResize, toolbar, sidebar, grid, photo, inspector, page }: ShellProps) {
    const ref = useRef<HTMLDivElement>(null);
    const windowWidth = useWindowWidth();
    const widths = fitPanes(windowWidth, layout);
    const cull = layout.view === 'cull';

    const divider = (pane: Pane, label: string, direction: 1 | -1, className: string) => {
        const range = paneRange(pane, windowWidth, layout);
        const settle = () => {
            if (!ref.current?.hasAttribute('data-resizing')) return;
            ref.current.removeAttribute('data-resizing');
            window.dispatchEvent(new Event(PANES_SETTLED));
        };
        return (
            <PaneDivider
                label={label}
                value={widths[pane]}
                {...range}
                direction={direction}
                className={className}
                // While a divider moves only this variable changes, so nothing renders.
                onDrag={width => {
                    ref.current?.setAttribute('data-resizing', '');
                    ref.current?.style.setProperty(`--${pane}-width`, `${width}px`);
                }}
                onResize={width => { settle(); onResize(pane, width); }}
                onReset={() => { settle(); onResize(pane, null); }}
            />
        );
    };

    const columns = {
        '--sidebar-width': `${widths.sidebar}px`,
        '--grid-width': `${widths.grid}px`,
        '--inspector-width': `${widths.inspector}px`,
    } as CSSProperties;

    return (
        <div ref={ref} className={`${styles.shell} ${isMac() ? styles.mac : ''} ${cull ? '' : styles.gridView}`} style={columns}>
            <div className={styles.toolbar}>{toolbar}</div>
            {/* Hidden, not removed, so that a panel keeps what was open in it. */}
            <div className={styles.sidebar} hidden={layout.hidden.sidebar}>{sidebar}</div>
            {!layout.hidden.sidebar && divider('sidebar', 'Sidebar width', 1, styles.sidebarDivider)}
            {/* Covered, not hidden: display: none would lose where the grid was scrolled to. */}
            <main className={`${styles.grid} ${page ? styles.covered : ''}`} hidden={cull && layout.strip}>{grid}</main>
            {cull && !layout.strip && !page && divider('grid', 'Grid width', 1, styles.gridDivider)}
            {/* With the grid away, the photo and its strip are the middle of the window. A role, not
                another element: that would draw the photo anew and lose its zoom or place in a video. */}
            {cull && <div role={layout.strip ? 'main' : undefined} className={`${styles.photo} ${page ? styles.covered : ''}`}>{photo}</div>}
            {page && <main className={styles.page}>{page}</main>}
            {!layout.hidden.inspector && divider('inspector', 'Inspector width', -1, styles.inspectorDivider)}
            <aside className={styles.inspector} aria-label="Inspector" hidden={layout.hidden.inspector}>{inspector}</aside>
        </div>
    );
}
