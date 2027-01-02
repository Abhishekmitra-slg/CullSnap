import { useEffect, useState, type MouseEvent, type ReactNode } from 'react';
import { Download, Image, LayoutGrid, PanelLeft, PanelRight, Users } from 'lucide-react';
import { WindowIsFullscreen, WindowToggleMaximise } from '../../wailsjs/runtime/runtime';
import { isMac } from '../platform';
import { formatCount } from '../numbers';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import type { View } from './layout';
import { useProgramRequests } from '../connect/requestsStore';
import styles from './Toolbar.module.css';

interface ToolbarProps {
    /** The name of the open folder, '' for none. */
    name: string;
    count: number;
    onShowFolder: () => void;
    view: View;
    onView: (view: View) => void;
    peopleShown: boolean;
    onPeople: () => void;
    sidebarShown: boolean;
    onToggleSidebar: () => void;
    inspectorShown: boolean;
    /** Whether Activity, with the cards of connected programs, is on screen. */
    cardsShown: boolean;
    onToggleInspector: () => void;
    picked: number;
    exporting: boolean;
    /** Similar shots are being moved, which an export would cut in half. */
    moving: boolean;
    canExport: boolean;
    onExport: () => void;
    /** The filters and the order of the photos, between the views and the buttons. */
    filters?: ReactNode;
}

const icon = { size: 16, strokeWidth: 1.5 };

// On the Mac the toolbar is the title bar, and has to leave room for the window
// buttons, which are gone in full screen.
function useFullscreen(): boolean {
    const [fullscreen, setFullscreen] = useState(false);
    useEffect(() => {
        if (!isMac()) return;
        const check = () => {
            Promise.resolve(WindowIsFullscreen())
                .then(is => setFullscreen(Boolean(is)))
                .catch(e => console.error('[toolbar] failed to ask about full screen:', e));
        };
        check();
        window.addEventListener('resize', check);
        return () => window.removeEventListener('resize', check);
    }, []);
    return fullscreen;
}

export function Toolbar(props: ToolbarProps) {
    const asked = useProgramRequests().length;
    // The dot leads to the cards, so it goes once they are on screen.
    const waiting = asked > 0 && !props.cardsShown;
    const fullscreen = useFullscreen();
    const mac = isMac();

    // Wails doesn't zoom on a double click into a page that takes the title bar's place.
    const zoom = (e: MouseEvent) => {
        if (mac && !(e.target as HTMLElement).closest('button')) WindowToggleMaximise();
    };

    return (
        <header
            className={[styles.toolbar, mac && styles.drag, mac && !fullscreen && styles.windowButtons].filter(Boolean).join(' ')}
            onDoubleClick={zoom}
        >
            <IconButton label="Sidebar" shortcut="mod+b" pressed={props.sidebarShown} icon={<PanelLeft {...icon} />} onClick={props.onToggleSidebar} />
            <div className={styles.shoot}>
                {props.name && (
                    <>
                        <button type="button" className={styles.name} title="Show the folder" onClick={props.onShowFolder}>
                            {props.name}
                        </button>
                        <span className={styles.count}>{formatCount(props.count)} {props.count === 1 ? 'photo' : 'photos'}</span>
                    </>
                )}
            </div>
            <div className={styles.views} role="group" aria-label="View">
                <Button kind="quiet" size="small" shortcut="g" aria-pressed={!props.peopleShown && props.view === 'grid'} icon={<LayoutGrid {...icon} />} onClick={() => props.onView('grid')}>
                    Grid
                </Button>
                <Button kind="quiet" size="small" shortcut="e" aria-pressed={!props.peopleShown && props.view === 'cull'} icon={<Image {...icon} />} onClick={() => props.onView('cull')}>
                    Cull
                </Button>
                <Button kind="quiet" size="small" aria-pressed={props.peopleShown} disabled={!props.name} icon={<Users {...icon} />} onClick={props.onPeople}>
                    People
                </Button>
            </div>
            <div className={styles.space}>{props.filters}</div>
            {/* The dot says that something waits in Activity. */}
            <span className={waiting ? styles.attention : undefined}>
                <IconButton label={waiting ? `Inspector, ${asked} waiting for you` : 'Inspector'} shortcut="i" pressed={props.inspectorShown} icon={<PanelRight {...icon} />} onClick={props.onToggleInspector} />
            </span>
            <Button
                kind={props.picked > 0 ? 'primary' : 'plain'}
                disabled={(props.picked === 0 && !props.canExport) || props.exporting || props.moving}
                icon={<Download {...icon} />}
                onClick={props.onExport}
            >
                {props.exporting ? 'Exporting...' : `Export (${props.picked})`}
            </Button>
        </header>
    );
}
