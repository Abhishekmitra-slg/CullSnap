import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react';
import { ChevronDown, ChevronRight, MoreHorizontal, X } from 'lucide-react';
import {
    GetLatestFaceMerge, GetVLMRankingsForFolder, HideFaceCluster, MergeFaceClusters, RenameFaceCluster, UndoFaceMerge,
} from '../../wailsjs/go/app/App';
import type {VLMRankingGroupRow} from '../backend';
import { reportError } from '../errorLog';
import { messageOf } from '../settings/useSettings';
import { formatCount } from '../numbers';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { BestFirst } from './BestFirst';
import { MergePeopleModal } from './MergePeopleModal';
import { isAutoNamed, sortPeople, takeFocus, type Person } from './people';
import { PersonMenu } from './PersonMenu';
import { PersonPicture } from './PersonPicture';
import styles from './PeopleView.module.css';
import {isPanelEscape} from '../shortcuts';
import {visible} from '../assistant/parseMarkdown';

interface PeopleViewProps {
    people: Person[];
    hiddenPeople: Person[];
    currentDir: string;
    isAnalyzing: boolean;
    /** Rankings are read again when the scores change. */
    scores: object;
    /** The people the photos are filtered by. */
    filtered: number[];
    /** Shows the photos of one person. */
    onShow: (id: number) => void;
    /** Shows one photo among those of a person. */
    onShowPhoto: (id: number, path: string) => void;
    pictureOf: (path: string) => string;
    /** Called after renaming, merging or hiding a person. Also after a failure,
     *  because the list shown is then likely out of date. */
    onPeopleChanged: () => void;
    onClose: () => void;
    /** A change that an assistant asks for, put before the person here. */
    asked?: PeopleAsk | null;
}

/** What an assistant asks to do to people. */
export interface PeopleAsk {
    kind: 'name' | 'hide' | 'merge';
    people: readonly number[];
    name?: string;
    /** The assistant that asks. */
    askedBy?: string;
}

/**
 * One tile for each person, shown in place of the photos. Render it only while it is
 * open. data-takes-keys keeps the photo shortcuts off behind it.
 */
export function PeopleView(props: PeopleViewProps) {
    const { people, hiddenPeople, currentDir, isAnalyzing, scores, filtered, onPeopleChanged, onClose } = props;
    const [editing, setEditing] = useState<number | null>(null);
    const [editValue, setEditValue] = useState('');
    // The person whose menu started a merge, and then the one chosen to merge with.
    const [mergeSource, setMergeSource] = useState<number | null>(null);
    const [mergeWith, setMergeWith] = useState<number | null>(null);
    const [menu, setMenu] = useState<{ x: number; y: number; id: number } | null>(null);
    const [showHidden, setShowHidden] = useState(false);
    const [rankings, setRankings] = useState<VLMRankingGroupRow[]>([]);
    const [ranked, setRanked] = useState<number | null>(null);
    const view = useRef<HTMLElement>(null);

    // Rankings carry the names of the people, so they change along with them.
    const names = people.map(p => `${p.id}:${p.label}`).join('\n');
    useEffect(() => {
        if (!currentDir) return;
        let cancelled = false;
        (async () => {
            try {
                const result = await GetVLMRankingsForFolder(currentDir);
                if (!cancelled) setRankings(Array.isArray(result) ? result : []);
            } catch (e) {
                reportError('rankings', e);
                if (!cancelled) setRankings([]);
            }
        })();
        return () => { cancelled = true; };
    }, [currentDir, scores, names]);
    const rankingOf = (person: Person) => rankings.find(r => r.groupLabel === person.label && r.rankings?.length > 0);

    // A new analysis can remove either person while the user is choosing.
    // Taken up once, as if the person had started it: they still finish it.
    const [taken, setTaken] = useState<PeopleAsk | null>(null);
    // Only the merge dialog that a request opened says who asked for it.
    const [mergeAsker, setMergeAsker] = useState<string>();
    const [hiding, setHiding] = useState<number | null>(null);
    // A name that an assistant asks for is never put into the rename field, which
    // saves when it loses the focus: only the button here saves it.
    const [naming, setNaming] = useState<{ id: number; name: string } | null>(null);
    if (props.asked && props.asked !== taken && people.length > 0) {
        setTaken(props.asked);
        const [first, second] = props.asked.people;
        setHiding(null);
        setNaming(null);
        if (props.asked.kind === 'name') {
            setNaming({ id: first, name: props.asked.name ?? '' });
        } else if (props.asked.kind === 'merge') {
            setMergeSource(first);
            setMergeWith(second);
            setMergeAsker(props.asked.askedBy);
        } else {
            setHiding(first);
        }
    }
    const toHide = people.find(p => p.id === hiding);
    const toName = people.find(p => p.id === naming?.id);

    const mergePerson = people.find(p => p.id === mergeSource);
    const mergePartner = mergePerson && people.find(p => p.id === mergeWith);
    const merging = mergePerson !== undefined;
    const menuPerson = people.find(p => p.id === menu?.id);
    const rankedPerson = people.find(p => p.id === ranked);
    const ranking = rankedPerson && rankingOf(rankedPerson);

    // A merge can only be undone for a while, so a name that the user typed is only dropped when they say so.
    const mergeChoices = (() => {
        if (!mergePerson || !mergePartner) return [];
        const named = [mergePerson, mergePartner].filter(p => !isAutoNamed(p.label));
        if (named.length === 0) return [mergePartner];
        return named.length === 2 && named[0].label === named[1].label ? [mergePartner] : named;
    })();

    const tile = (id: number | null) => view.current?.querySelector<HTMLElement>(`[data-person="${id}"]`);

    const endMerge = useCallback((focusId: number | null) => {
        setMergeSource(null);
        setMergeWith(null);
        setMergeAsker(undefined);
        // The button that had the focus goes away. Keyboard users continue at the person.
        view.current?.querySelector<HTMLElement>(`[data-person="${focusId}"]`)?.focus();
    }, []);

    // The menu button is gone while merging, so move the focus to the person beside it.
    // Without scrolling, which would put someone else under the pointer.
    useEffect(() => {
        if (!merging) return;
        const source = view.current?.querySelector(`[data-person="${mergeSource}"]`)?.closest('li');
        const beside = source?.nextElementSibling ?? source?.previousElementSibling;
        (beside?.querySelector<HTMLElement>('[data-person]')
            ?? view.current?.querySelector<HTMLElement>('[data-notice] button'))?.focus({ preventScroll: true });
    }, [merging, mergeSource]);

    // The focus comes into the view and goes back to where it was when it closes.
    useEffect(() => {
        const before = document.activeElement;
        view.current?.focus();
        return () => { if (before instanceof HTMLElement && before.isConnected) before.focus(); };
    }, []);

    const onEscape = useEffectEvent((e: KeyboardEvent) => {
        // A dialog or menu above the view takes Escape itself, and so does a name being typed.
        if (e.key !== 'Escape' || isPanelEscape(e) || document.querySelector('[aria-modal="true"], [role="menu"]')) return;
        if (e.target instanceof HTMLInputElement) return;
        // The key ends here: it means something to the photo shortcuts, too.
        e.preventDefault();
        e.stopImmediatePropagation();
        if (mergeSource !== null) endMerge(mergeSource);
        else if (ranked !== null) setRanked(null);
        else onClose();
    });
    useEffect(() => {
        const handler = (e: KeyboardEvent) => onEscape(e);
        window.addEventListener('keydown', handler, true);
        return () => window.removeEventListener('keydown', handler, true);
    }, []);

    // The latest merge, which can be taken back until the people are grouped again.
    const [merged, setMerged] = useState<{ into: number; name: string; problem?: string } | null>(null);
    // A reply that comes after another folder is shown is about the wrong one.
    const shownDir = useRef(currentDir);
    useEffect(() => { shownDir.current = currentDir; }, [currentDir]);
    const offerLatest = useCallback(() => {
        if (!currentDir) return;
        GetLatestFaceMerge(currentDir)
            .then(latest => {
                if (shownDir.current !== currentDir) return;
                setMerged(latest?.into ? { into: latest.into, name: latest.name } : null);
            })
            .catch((e: unknown) => reportError('the latest merge of people', e));
    }, [currentDir]);
    // Also one made on an earlier visit.
    useEffect(() => { offerLatest(); }, [offerLatest, people.length]);
    const undoMerge = ({ into }: { into: number }) => {
        UndoFaceMerge(into)
            .then(offerLatest)
            .catch((e: unknown) => {
                reportError('undo a merge of people', e);
                setMerged(m => m && { ...m, problem: messageOf(e) });
            })
            .finally(onPeopleChanged);
    };
    const merge = (keptId: number) => {
        if (!mergePerson || !mergePartner) return;
        const goneId = keptId === mergePerson.id ? mergePartner.id : mergePerson.id;
        console.debug('[people] merging person', goneId, 'into', keptId);
        const gone = goneId === mergePerson.id ? mergePerson : mergePartner;
        MergeFaceClusters(goneId, keptId)
            .then(() => setMerged({ into: keptId, name: gone.label }))
            .catch((e: unknown) => reportError('merge people', e))
            .finally(onPeopleChanged);
        endMerge(keptId);
    };
    const rename = (id: number, label: string) => {
        if (label.trim()) {
            RenameFaceCluster(id, label.trim())
                .catch((e: unknown) => reportError('rename a person', e))
                .finally(onPeopleChanged);
        }
        setEditing(null);
    };
    const hide = (id: number, hidden: boolean) => {
        HideFaceCluster(id, hidden)
            .catch((e: unknown) => reportError('hide a person', e))
            .finally(onPeopleChanged);
    };
    const startRename = (person: Person) => { setEditing(person.id); setEditValue(person.label); };
    const choose = (id: number) => {
        if (!merging) props.onShow(id);
        else if (id === mergeSource) endMerge(mergeSource);
        else setMergeWith(id);
    };
    const closeMenu = useCallback(() => setMenu(null), []);

    return (
        <section ref={view} className={styles.view} aria-label="People" data-takes-keys data-guide="people" tabIndex={-1}>
            <header className={styles.header}>
                <h2>People</h2>
                <IconButton label="Close people" shortcut="escape" icon={<X size={16} strokeWidth={1.5} />} onClick={onClose} />
            </header>
            {ranking && rankedPerson ? (
                <BestFirst
                    name={rankedPerson.label}
                    ranking={ranking}
                    pictureOf={props.pictureOf}
                    onShowPhoto={path => props.onShowPhoto(rankedPerson.id, path)}
                    onBack={() => { setRanked(null); requestAnimationFrame(() => tile(rankedPerson.id)?.focus()); }}
                />
            ) : (
                <>
                    {/* One row of a fixed height, so that the people below never move from
                        under the pointer when a merge starts. */}
                    <div className={styles.notice} data-notice>
                        {mergePerson && (
                            <>
                                <span role="status">Choose who to merge with {mergePerson.label}</span>
                                <Button kind="quiet" size="small" onClick={() => endMerge(mergePerson.id)}>Cancel</Button>
                            </>
                        )}
                        {!mergePerson && toHide && (
                            <>
                                <span role="status">Hide {toHide.label}?</span>
                                <Button kind="quiet" size="small" onClick={() => { hide(toHide.id, true); setHiding(null); }}>Hide</Button>
                                <Button kind="quiet" size="small" onClick={() => setHiding(null)}>Keep</Button>
                            </>
                        )}
                        {!mergePerson && !toHide && toName && naming && (
                            <>
                                <span role="status">Name {toName.label} “{visible(naming.name)}”?</span>
                                <Button kind="quiet" size="small" onClick={() => { rename(toName.id, naming.name); setNaming(null); }}>Name</Button>
                                <Button kind="quiet" size="small" onClick={() => setNaming(null)}>Cancel</Button>
                            </>
                        )}
                        {!mergePerson && !toHide && !toName && merged && (
                            <>
                                <span role="status">{merged.problem ?? `Merged ${merged.name}`}</span>
                                {!merged.problem && <Button kind="quiet" size="small" onClick={() => undoMerge(merged)}>Undo</Button>}
                            </>
                        )}
                    </div>
                    {people.length === 0 ? (
                        <p className={styles.quiet}>
                            {isAnalyzing ? 'Looking for people…' : hiddenPeople.length > 0 ? 'Everyone found is hidden' : 'No people detected'}
                        </p>
                    ) : (
                        <ul className={styles.tiles}>
                            {sortPeople(people).map(person => (
                                <li
                                    key={person.id}
                                    className={`${styles.tile} ${merging && mergeSource !== person.id ? styles.target : ''}`}
                                    onContextMenu={e => { e.preventDefault(); setMenu({ x: e.clientX, y: e.clientY, id: person.id }); }}
                                >
                                    <button
                                        type="button"
                                        className={styles.face}
                                        data-person={person.id}
                                        aria-label={merging && mergeSource !== person.id ? `Merge with ${person.label}` : `Filter by ${person.label}`}
                                        aria-pressed={merging ? undefined : filtered.includes(person.id)}
                                        onClick={() => choose(person.id)}
                                    >
                                        <PersonPicture person={person} />
                                    </button>
                                    {editing === person.id ? (
                                        <input
                                            className={styles.nameInput}
                                            aria-label={`Name of ${person.label}`}
                                            value={editValue}
                                            onChange={e => setEditValue(e.target.value)}
                                            // Typing replaces the old name.
                                            onFocus={e => e.currentTarget.select()}
                                            onKeyDown={e => {
                                                if (e.key === 'Enter') rename(person.id, editValue);
                                                if (e.key === 'Escape') setEditing(null);
                                            }}
                                            onBlur={() => rename(person.id, editValue)}
                                            ref={takeFocus}
                                        />
                                    ) : (
                                        <button
                                            type="button"
                                            className={styles.name}
                                            title={merging ? undefined : 'Rename'}
                                            onClick={() => (merging ? choose(person.id) : startRename(person))}
                                        >
                                            {person.label}
                                        </button>
                                    )}
                                    <span className={styles.quiet}>{formatCount(person.count)} {person.count === 1 ? 'photo' : 'photos'}</span>
                                    {!merging && (
                                        <>
                                            {rankingOf(person) && (
                                                <Button kind="quiet" size="small" aria-label={`Best first: ${person.label}`} onClick={() => setRanked(person.id)}>
                                                    Best first
                                                </Button>
                                            )}
                                            <button
                                                type="button"
                                                className={styles.more}
                                                title="Rename, merge or hide"
                                                aria-label={`Rename, merge or hide ${person.label}`}
                                                aria-haspopup="menu"
                                                onClick={e => {
                                                    const button = e.currentTarget.getBoundingClientRect();
                                                    setMenu({ x: button.left, y: button.bottom + 4, id: person.id });
                                                }}
                                            >
                                                <MoreHorizontal size={14} />
                                            </button>
                                        </>
                                    )}
                                </li>
                            ))}
                        </ul>
                    )}
                    {hiddenPeople.length > 0 && (
                        <div className={styles.hidden}>
                            <Button
                                kind="quiet"
                                size="small"
                                aria-expanded={showHidden}
                                icon={showHidden ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                                onClick={() => setShowHidden(!showHidden)}
                            >
                                Hidden people ({hiddenPeople.length})
                            </Button>
                            {showHidden && (
                                <ul>
                                    {hiddenPeople.map(person => (
                                        <li key={person.id}>
                                            <span className={styles.small}><PersonPicture person={person} /></span>
                                            <span>{person.label}</span>
                                            <Button size="small" aria-label={`Show ${person.label} again`} onClick={() => hide(person.id, false)}>
                                                Show again
                                            </Button>
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </div>
                    )}
                </>
            )}

            {menuPerson && menu && (
                <PersonMenu
                    key={menuPerson.id}
                    x={menu.x}
                    y={menu.y}
                    label={menuPerson.label}
                    onRename={() => startRename(menuPerson)}
                    onMerge={() => { setMergeSource(menuPerson.id); setMergeWith(null); setMergeAsker(undefined); }}
                    onHide={() => hide(menuPerson.id, true)}
                    onClose={closeMenu}
                />
            )}

            {mergePerson && mergePartner && (
                <MergePeopleModal
                    askedBy={mergeAsker}
                    first={mergePerson}
                    second={mergePartner}
                    choices={mergeChoices}
                    onMerge={merge}
                    onCancel={() => endMerge(mergePerson.id)}
                />
            )}
        </section>
    );
}
