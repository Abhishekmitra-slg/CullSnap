import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { ArrowRight, Search } from 'lucide-react';
import { KeyTable } from '../command-box/KeyTable';
import { keyRows, type CommandGroup } from '../commands';
import { SECTIONS, type SectionId, type Setting } from '../settings/settings';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import { Kbd } from '../ui/Kbd/Kbd';
import { Changes } from './Changes';
import { GROUPS, type Page, type System } from './page';
import { PAGES } from './pages';
import { commandOf, keyOf, pageOf, searchGuide, settingOf, type Hit } from './search';
import { blocksOf, covers, type Inline } from './text';
import styles from './Guide.module.css';

/** The last page of the list, which is made from the change log. */
export const CHANGES = 'changes';
const CHANGES_TITLE = 'What changed';

const KEY_GROUPS: readonly CommandGroup[] = ['Photo', 'Go', 'View', 'Shoot', 'App'];

// Where the reader was. The guide covers the photos, so it is closed to do a step
// and opened again for the next one.
const last = { page: PAGES[0].id, scroll: 0 };

export interface GuideProps {
    /** The page to open. Without it, the one that was read last. */
    page?: string;
    /** The system, as the backend names it. '' while it is not known. */
    os: string;
    /** Opens a setting. Left out while a dialog is open below, which that would lose. */
    onSetting?: (section: SectionId, title: string) => void;
    /** Opens the command box, for what the guide doesn't know. Left out like onSetting. */
    onCommands?: () => void;
    /** Opens the list of all keys. Left out like onSetting. */
    onShortcuts?: () => void;
    onClose: () => void;
}

/** The guide: one page for each thing CullSnap does, with a list and a search. */
export function Guide({ page: asked, os, onSetting, onCommands, onShortcuts, onClose }: GuideProps) {
    const [chosen, setChosen] = useState(() => asked ?? last.page);
    const [query, setQuery] = useState('');
    const searching = query.trim() !== '';
    const hits = searching ? searchGuide(query) : [];
    // While typing, the best page shows beside the results. Without the search, the chosen one is back.
    const shown = hits[0]?.page.id ?? chosen;
    const scroller = useRef<HTMLDivElement>(null);
    const heading = useRef<HTMLHeadingElement>(null);

    useLayoutEffect(() => {
        if (!scroller.current) return;
        if (shown !== last.page) Object.assign(last, { page: shown, scroll: 0 });
        scroller.current.scrollTop = last.scroll;
    }, [shown]);

    // A dialog below hears Escape too, and would close with the guide.
    const onEscape = useEffectEvent((e: KeyboardEvent) => {
        if (e.key !== 'Escape') return;
        e.preventDefault();
        e.stopImmediatePropagation();
        if (query) setQuery('');
        else onClose();
    });
    useEffect(() => {
        const handler = (e: KeyboardEvent) => onEscape(e);
        window.addEventListener('keydown', handler, true);
        return () => window.removeEventListener('keydown', handler, true);
    }, []);

    const open = (id: string) => {
        setChosen(id);
        setQuery('');
        // A screen reader goes on at the page. Without scrolling, which the page does itself.
        requestAnimationFrame(() => heading.current?.focus({ preventScroll: true }));
    };

    const page = pageOf(shown);
    const at = PAGES.findIndex(p => p.id === shown);
    const next = at < 0 ? undefined : PAGES[at + 1];

    return (
        <Dialog title="CullSnap guide" size="wide" onClose={onClose} initialFocus={heading}>
            <div className={styles.guide}>
                <div className={styles.side}>
                    <label className={styles.search}>
                        <Search size={14} strokeWidth={1.5} aria-hidden="true" />
                        <input type="search" aria-label="Search the guide" placeholder="Search" value={query}
                            onChange={e => setQuery(e.target.value)}
                            onKeyDown={e => { if (e.key === 'Enter' && hits.length > 0) open(shown); }} />
                    </label>
                    {searching ? <Results hits={hits} shown={shown} onOpen={open} onCommands={onCommands} />
                        : <List shown={shown} onOpen={open} />}
                </div>
                <div ref={scroller} className={styles.page} onScroll={e => { last.scroll = e.currentTarget.scrollTop; }}>
                    <h2 ref={heading} tabIndex={-1}>{page?.title ?? CHANGES_TITLE}</h2>
                    {page ? <PageText page={page} os={os} onOpen={open} onSetting={onSetting} onShortcuts={onShortcuts} /> : <Changes />}
                    {next && (
                        <div className={styles.next}>
                            <Button kind="quiet" onClick={() => open(next.id)}>
                                Next: {next.title} <ArrowRight size={14} strokeWidth={1.5} aria-hidden="true" />
                            </Button>
                        </div>
                    )}
                </div>
            </div>
        </Dialog>
    );
}

function List({ shown, onOpen }: { shown: string; onOpen: (id: string) => void }) {
    const entry = (id: string, title: string) => (
        <li key={id}>
            <button type="button" aria-current={id === shown ? 'page' : undefined}
                // Opened from the command box, the page can be far down the list.
                ref={id === shown ? button => button?.scrollIntoView?.({ block: 'nearest' }) : undefined}
                onClick={() => onOpen(id)}>
                {title}
            </button>
        </li>
    );
    return (
        <nav className={styles.list} aria-label="Pages of the guide">
            {GROUPS.map(group => (
                <div key={group}>
                    <h3>{group}</h3>
                    <ul>
                        {PAGES.filter(page => page.group === group).map(page => entry(page.id, page.title))}
                        {group === GROUPS.at(-1) && entry(CHANGES, CHANGES_TITLE)}
                    </ul>
                </div>
            ))}
        </nav>
    );
}

function Results({ hits, shown, onOpen, onCommands }: { hits: Hit[]; shown: string; onOpen: (id: string) => void; onCommands?: () => void }) {
    return (
        <div className={styles.results}>
            <p role="status" className={styles.quiet}>
                {hits.length === 0 ? 'Nothing found in the guide.' : hits.length === 1 ? '1 page' : `${hits.length} pages`}
            </p>
            {hits.length === 0 && onCommands && <Button size="small" onClick={onCommands}>Search in the command box</Button>}
            <ul aria-label="Pages found">
                {hits.map(({ page, line }) => (
                    <li key={page.id}>
                        <button type="button" aria-current={page.id === shown ? 'page' : undefined} onClick={() => onOpen(page.id)}>
                            <strong>{page.title}</strong>
                            <span>{line}</span>
                        </button>
                    </li>
                ))}
            </ul>
        </div>
    );
}

type OnSetting = GuideProps['onSetting'];

/** The name of a setting: a button that opens it, or only where it is. */
function SettingName({ setting, onSetting }: { setting: Setting; onSetting: OnSetting }) {
    if (!onSetting) return <>Settings, {SECTIONS.find(s => s.id === setting.section)?.title}, <strong>{setting.title}</strong></>;
    return (
        <button type="button" className={styles.link} onClick={() => onSetting(setting.section, setting.title)}>
            {setting.title}
        </button>
    );
}

interface PageTextProps {
    page: Page;
    os: string;
    onOpen: (id: string) => void;
    onSetting: OnSetting;
    onShortcuts: GuideProps['onShortcuts'];
}

function PageText({ page, os, onOpen, onSetting, onShortcuts }: PageTextProps) {
    // A setting that only a Mac has can't be opened elsewhere.
    const settings = (page.settings ?? []).flatMap(id => settingOf(id) ?? []).filter(setting => !setting.macOnly || os === 'darwin');
    const rows = keyRows().filter(row => row.commands.some(id => covers(page.commands, id)));
    const note = page.onSystem?.[os as System];

    const written = (part: Inline): ReactNode => {
        switch (part.kind) {
        case 'name': return <strong>{part.text}</strong>;
        case 'key': {
            const command = commandOf(part.id);
            return command && <Kbd keys={keyOf(command)} />;
        }
        case 'setting': {
            const setting = settingOf(part.id);
            return setting && <SettingName setting={setting} onSetting={!setting.macOnly || os === 'darwin' ? onSetting : undefined} />;
        }
        case 'page': {
            const other = pageOf(part.id);
            return other && <button type="button" className={styles.link} onClick={() => onOpen(other.id)}>{other.title}</button>;
        }
        default: return part.text;
        }
    };
    const line = (parts: readonly Inline[]) => parts.map((part, i) => <span key={i}>{written(part)}</span>);

    return (
        <>
            <p className={styles.summary}>{page.summary}</p>
            {note && <p role="note" className={styles.note}>{note}</p>}
            {blocksOf(page.text).map((block, i) => {
                switch (block.kind) {
                case 'heading': return <h3 key={i}>{line(block.parts)}</h3>;
                case 'paragraph': return <p key={i}>{line(block.parts)}</p>;
                case 'steps': return <ol key={i}>{block.items.map((item, n) => <li key={n}>{line(item)}</li>)}</ol>;
                case 'points': return <ul key={i}>{block.items.map((item, n) => <li key={n}>{line(item)}</li>)}</ul>;
                }
            })}
            {rows.length > 0 && (
                <>
                    <h3>Keys</h3>
                    <KeyTable groups={KEY_GROUPS.map(group => ({ group, rows: rows.filter(row => row.group === group) }))} />
                    {onShortcuts && <Button size="small" onClick={onShortcuts}>Show all keys</Button>}
                </>
            )}
            {settings.length > 0 && (
                <>
                    <h3>Settings for this</h3>
                    <dl className={styles.settings}>
                        {settings.map(setting => (
                            <div key={setting.id}>
                                <dt><SettingName setting={setting} onSetting={onSetting} /></dt>
                                {setting.help && <dd>{setting.help}</dd>}
                            </div>
                        ))}
                    </dl>
                </>
            )}
        </>
    );
}
