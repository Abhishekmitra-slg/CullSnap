import type { Canvas } from '../loupe/canvas';
import { Fragment, useEffect, useEffectEvent, useRef, useState } from 'react';
import { Search, X } from 'lucide-react';
import { useProviders } from '../cloudai/providers';
import type { ThemeChoice } from '../theme';
import { IconButton } from '../ui/IconButton/IconButton';
import { CONTROLS, type Context } from './controls';
import { useAssistants } from './useAssistants';
import { useProgramsOffered } from '../connect/useProgramsOffered';
import { search, SECTIONS, SETTINGS, type SectionId, type Setting, type SettingId } from './settings';
import { useSaveStates, useSettings } from './useSettings';
import styles from './settings.module.css';
import {isPanelEscape} from '../shortcuts';

interface SettingsViewProps {
    initialSection?: SectionId;
    /** What the search starts with, to show one setting. */
    initialQuery?: string;
    theme: ThemeChoice;
    /** The theme applies and is saved by its owner. */
    onThemeChange: (theme: ThemeChoice) => void;
    /** Whether a RAW and its JPEG are one photo, saved with the layout. */
    pairs: boolean;
    onPairs: (pairs: boolean) => void;
    advance: boolean;
    onAdvance: (advance: boolean) => void;
    strip: boolean;
    onStrip: (strip: boolean) => void;
    canvas: Canvas;
    onCanvas: (canvas: Canvas) => void;
    /** The size of the grid's cells, saved with the layout by its owner. */
    cellSize: number;
    onCellSize: (size: number) => void;
    onOpenAbout: () => void;
    onOpenWhatsNew: () => void;
    setupAIOpen: boolean;
    onSetUpAI: () => void;
    /** The open photo, shown as the sample of what a provider would get. */
    photoPath?: string;
    onClose: () => void;
    /** AI analysis was switched on or off, which the window behind also shows. */
    onAIChanged?: () => void;
}

/**
 * The settings, shown in place of the photos. A change is saved at once. Render it only
 * while it is open. data-takes-keys keeps the photo shortcuts off behind it.
 */
export function SettingsView({ initialSection = 'general', initialQuery = '', photoPath = '', onClose, onAIChanged, ...rest }: SettingsViewProps) {
    const [section, setSection] = useState<SectionId>(initialSection);
    const [query, setQuery] = useState(initialQuery);
    const [version, setVersion] = useState(0);
    const { states, report } = useSaveStates();
    const { config, problem, save, reload } = useSettings(report);
    const analysis = config?.aiScoringEnabled;
    useEffect(() => {
        if (analysis !== undefined) onAIChanged?.();
    }, [analysis, onAIChanged]);
    const searchBox = useRef<HTMLInputElement>(null);
    const navButtons = useRef<Partial<Record<SectionId, HTMLButtonElement | null>>>({});
    const providers = useProviders(version);
    const hasAssistants = useAssistants() !== null;
    const hasPrograms = useProgramsOffered() !== null;

    useEffect(() => {
        const before = document.activeElement;
        searchBox.current?.focus();
        return () => { if (before instanceof HTMLElement && before.isConnected) before.focus(); };
    }, []);

    const onEscape = useEffectEvent((e: KeyboardEvent) => {
        // A dialog, menu or list above the view takes Escape itself. A list that has
        // been closed stays in the page, hidden, so only one that is shown counts.
        if (e.key !== 'Escape' || isPanelEscape(e) || document.querySelector('[aria-modal="true"], [role="menu"]')
            || [...document.querySelectorAll('[role="listbox"]')].some(list => !list.closest('[hidden]'))) return;
        // The key ends here. The view is gone before the photo shortcuts would hear it,
        // and Escape means something to them too.
        e.preventDefault();
        e.stopImmediatePropagation();
        if (query && e.target === searchBox.current) setQuery('');
        else onClose();
    });
    useEffect(() => {
        const handler = (e: KeyboardEvent) => onEscape(e);
        // Before the dialog closes, while it can still be seen.
        window.addEventListener('keydown', handler, true);
        return () => window.removeEventListener('keydown', handler, true);
    }, []);

    const searching = query.trim() !== '';
    const offered = (SETTINGS as readonly Setting[])
        .filter(setting => !setting.macOnly || config?.probe.OS === 'darwin')
        .filter(setting => setting.id !== 'assistants' || hasAssistants)
        .filter(setting => setting.id !== 'connectedPrograms' || hasPrograms);
    const shown = searching ? search(offered, query) : offered.filter(setting => setting.section === section);

    const row = (setting: Setting) => {
        const id = setting.id as SettingId;
        const state = states[id];
        const titleId = `setting-${id}`;
        const helpId = setting.help ? `${titleId}-help` : undefined;
        const off = setting.needsAI && !config?.aiScoringEnabled;
        const context: Context | null = config && {
            ...rest,
            config,
            labels: { 'aria-labelledby': titleId, 'aria-describedby': helpId },
            save,
            report,
            version,
            providers,
            photoPath,
            // The control that was used goes with its page, so focus moves to where it led.
            goTo: (to: SectionId) => { setSection(to); setQuery(''); navButtons.current[to]?.focus(); },
            refresh: () => { void reload(); setVersion(v => v + 1); },
        };
        return (
            <section key={id} className={setting.wide ? `${styles.row} ${styles.wide}` : styles.row} aria-labelledby={titleId}>
                <div className={styles.heading}>
                    <h3 id={titleId}>{setting.title}</h3>
                    <span role="status" className={styles.muted}>{state?.kind === 'saved' ? 'Saved' : ''}</span>
                </div>
                {setting.help && <p id={helpId} className={styles.help}>{setting.help}</p>}
                {off ? <p className={styles.help}>Turn on AI analysis to use this.</p> : context && CONTROLS[id](context)}
                {state?.kind === 'failed' && <div role="alert" className={styles.failed}>Not saved: {state.message}</div>}
            </section>
        );
    };

    return (
        <section className={styles.view} aria-label="Settings" data-takes-keys
            data-guide={searching ? 'settings' : SECTIONS.find(({ id }) => id === section)?.guide}>
            <header className={styles.header}>
                <h2>Settings</h2>
                <label className={styles.search}>
                    <Search size={14} strokeWidth={1.5} aria-hidden="true" />
                    <input ref={searchBox} type="search" aria-label="Search settings" placeholder="Search"
                        value={query} onChange={e => setQuery(e.target.value)} />
                </label>
                <IconButton label="Close settings" shortcut="escape" icon={<X size={16} strokeWidth={1.5} />} onClick={onClose} />
            </header>
            <div className={styles.body}>
                <nav className={styles.nav} aria-label="Sections of the settings">
                    {SECTIONS.filter(({ id }) => (id !== 'aiAssistants' || hasAssistants) && (id !== 'aiPrograms' || hasPrograms)).map(({ id, title, parent }) => (
                        <button key={id} type="button" ref={button => { navButtons.current[id] = button; }} className={parent ? styles.child : undefined} aria-current={!searching && id === section ? 'page' : undefined}
                            onClick={() => { setSection(id); setQuery(''); }}>
                            {title}
                        </button>
                    ))}
                </nav>
                <div className={styles.content}>
                    {problem && <div role="alert" className={styles.failed}>The settings could not be loaded: {problem}</div>}
                    {!config && !problem && <p className={styles.muted}>Loading…</p>}
                    {config && SECTIONS.map(({ id, title }) => {
                        const rows = shown.filter(setting => setting.section === id);
                        if (rows.length === 0) return null;
                        return (
                            <Fragment key={id}>
                                {searching && <div className={styles.group}>{title}</div>}
                                {rows.map(row)}
                            </Fragment>
                        );
                    })}
                    {config && shown.length === 0 && <p className={styles.muted}>No setting matches “{query}”.</p>}
                </div>
            </div>
        </section>
    );
}
