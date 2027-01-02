import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { ArrowDownUp, ChevronDown, ListFilter, X } from 'lucide-react';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import { ChoiceMenu, type ChoiceGroup } from '../ui/ChoiceMenu/ChoiceMenu';
import type { Counts, Filters, Order } from './filtering';
import styles from './FilterBar.module.css';

interface FilterBarProps {
    filters: Filters;
    counts: Counts;
    onChange: (change: Partial<Filters>) => void;
    onClear: () => void;
    order: Order;
    onOrder: (order: Order) => void;
    /** Capture times are still being read, so the order by them is not there yet. */
    reading: boolean;
    people: { id: number; label: string }[];
    /** What the chip of the filter by files is called. */
    runName?: string;
    /** Whether a RAW and its JPEG are shown as one photo. */
    pairs: boolean;
    onPairs: (pairs: boolean) => void;
}

// The room the chips need side by side. With less they are in one menu.
const CHIPS_NEED = 460;
// And with the Rejected chip, which is only there once something is rejected.
const REJECTED_NEEDS = 150;

const ORDER_NAMES: Record<Order, string> = { time: 'Capture time', name: 'Name', stars: 'Stars', score: 'AI score' };
const SCORES = [0, 50, 70, 85];
const icon = { size: 14, strokeWidth: 1.5 };

export function FilterBar({ filters, counts, onChange, onClear, order, onOrder, reading, people, pairs, onPairs, runName = 'One AI run' }: FilterBarProps) {
    const ref = useRef<HTMLDivElement>(null);
    const [width, setWidth] = useState(0);
    // What the chips took when they did not fit, and which chips those were.
    const [tooNarrow, setTooNarrow] = useState({ chips: '', width: 0 });
    const rejects = counts.flag.rejected > 0 || filters.flag === 'rejected';
    const need = CHIPS_NEED + (rejects ? REJECTED_NEEDS : 0);
    useLayoutEffect(() => {
        const bar = ref.current;
        if (!bar) return;
        const observer = new ResizeObserver(() => setWidth(bar.clientWidth));
        observer.observe(bar);
        return () => observer.disconnect();
    }, []);
    // Their words and counts differ, so what they need is also measured. Anything
    // shown can change it: a pressed chip adds "Clear filters", for one.
    const chips = JSON.stringify([filters, counts, order, reading, pairs, people, runName]);
    const narrow = width > 0 && (width < need || width < tooNarrow.width);
    useLayoutEffect(() => {
        const bar = ref.current;
        if (!bar) return;
        if (tooNarrow.chips !== chips && tooNarrow.width > 0) {
            // Tried again side by side, but not under an open menu, which would close.
            if (!bar.querySelector('[aria-expanded="true"]')) setTooNarrow({ chips, width: 0 });
        } else if (!narrow && bar.scrollWidth > bar.clientWidth
            && (tooNarrow.chips !== chips || tooNarrow.width !== bar.scrollWidth)) {
            setTooNarrow({ chips, width: bar.scrollWidth });
            // The observer may not have told of the newest width yet.
            setWidth(bar.clientWidth);
        }
    }, [narrow, chips, width, tooNarrow]);

    const { stars } = filters;
    // Whether a number of stars means only that many. Remembered while none is chosen.
    const [exactlyNext, setExactlyNext] = useState(false);
    const numbered = stars.mode === 'atLeast' || stars.mode === 'exactly';
    const exactly = numbered ? stars.mode === 'exactly' : exactlyNext;
    const mode = exactly ? 'exactly' : 'atLeast';
    const toggleExactly = () => {
        setExactlyNext(!exactly);
        if (numbered) onChange({ stars: { mode: exactly ? 'atLeast' : 'exactly', stars: stars.stars } });
    };
    const starGroups: ChoiceGroup[] = [{
        label: 'Stars',
        kind: 'one',
        choices: [
            { label: 'Any stars', checked: stars.mode === 'any', onSelect: () => onChange({ stars: { mode: 'any' } }) },
            ...[1, 2, 3, 4, 5].map(n => ({
                label: exactly ? `Exactly ${n}` : `${n} or more`,
                count: (exactly ? counts.exactly : counts.atLeast)[n - 1],
                checked: numbered && stars.stars === n,
                onSelect: () => onChange({ stars: { mode, stars: n } }),
            })),
            { label: 'No stars', count: counts.noStars, checked: stars.mode === 'none', onSelect: () => onChange({ stars: { mode: 'none' } }) },
        ],
    }, {
        label: '',
        kind: 'many',
        choices: [{ label: 'Exactly this many', checked: exactly, onSelect: toggleExactly }],
    }];
    const flags = (['picked', 'unreviewed', ...(rejects ? ['rejected' as const] : [])] as const).map(flag => ({
        label: { picked: 'Picked', unreviewed: 'Unreviewed', rejected: 'Rejected' }[flag],
        count: counts.flag[flag],
        checked: filters.flag === flag,
        onSelect: () => onChange({ flag: filters.flag === flag ? 'any' : flag }),
    }));
    const typeGroups: ChoiceGroup[] = [{
        label: 'Type',
        kind: 'one',
        choices: ([['any', 'All types'], ['raw', 'RAW'], ['jpeg', 'JPEG'], ['video', 'Video']] as const).map(([type, label]) => ({
            label, count: counts.type[type], checked: filters.type === type, onSelect: () => onChange({ type }),
        })),
    }, {
        label: '',
        kind: 'many',
        choices: [{ label: 'RAW and JPEG as one photo', checked: pairs, onSelect: () => onPairs(!pairs) }],
    }];
    const moreGroups: ChoiceGroup[] = [
        {
            label: 'Only',
            kind: 'many',
            choices: [
                { label: 'Exported', count: counts.exported, checked: filters.exported, onSelect: () => onChange({ exported: !filters.exported }) },
                { label: 'With faces', count: counts.hasFaces, checked: filters.hasFaces, onSelect: () => onChange({ hasFaces: !filters.hasFaces }) },
            ],
        },
        {
            label: 'AI score',
            kind: 'one',
            choices: SCORES.map(minScore => ({
                label: minScore === 0 ? 'Any score' : `${minScore} or more`,
                checked: filters.minScore === minScore,
                onSelect: () => onChange({ minScore }),
            })),
        },
        ...(people.length === 0 ? [] : [{
            label: 'People',
            kind: 'many' as const,
            choices: people.map(person => {
                const chosen = filters.people.includes(person.id);
                return {
                    label: person.label,
                    count: counts.people[person.id] ?? 0,
                    checked: chosen,
                    onSelect: () => onChange({ people: chosen ? filters.people.filter(id => id !== person.id) : [...filters.people, person.id] }),
                };
            }),
        }]),
    ];
    // Only once something other than you has marked a photo here: until then the
    // choice would say nothing.
    if (counts.markedBy.assistant > 0 || counts.markedBy.connection > 0 || filters.markedBy !== 'any') {
        moreGroups.push({
            label: 'Marked by',
            kind: 'one',
            choices: ([['any', 'Anyone'], ['person', 'You'], ['assistant', 'An assistant'], ['connection', 'A connected program']] as const).map(([maker, label]) => ({
                label, count: counts.markedBy[maker], checked: filters.markedBy === maker, onSelect: () => onChange({ markedBy: maker }),
            })),
        });
    }
    const orderGroups: ChoiceGroup[] = [{
        label: 'Order',
        kind: 'one',
        choices: (Object.keys(ORDER_NAMES) as Order[]).map(o => ({
            label: ORDER_NAMES[o], checked: order === o, onSelect: () => onOrder(o),
        })),
    }];

    const moreCount = [filters.exported, filters.hasFaces, filters.minScore > 0, filters.markedBy !== 'any'].filter(Boolean).length + filters.people.length;
    const count = moreCount + [stars.mode !== 'any', filters.flag !== 'any', filters.type !== 'any', filters.run.length > 0].filter(Boolean).length;
    const starsName = stars.mode === 'any' ? 'Stars'
        : stars.mode === 'none' ? 'No stars'
            : `${stars.mode === 'atLeast' ? '≥ ' : ''}${stars.stars} ★`;

    // A chip shows its value, so its name also says what the value is of.
    const trigger = (label: string, active: boolean, start?: ReactNode, of?: string) => (
        <Button
            kind="quiet"
            size="small"
            className={active ? styles.active : undefined}
            icon={start}
            aria-label={of && !label.startsWith(of) ? `${of}: ${label}` : undefined}
        >
            {label}
            <ChevronDown {...icon} aria-hidden="true" />
        </Button>
    );

    return (
        <div ref={ref} className={styles.bar} role="group" aria-label="Filters and order">
            {narrow ? (
                <ChoiceMenu
                    label="Filters"
                    trigger={trigger(count > 0 ? `Filters (${count})` : 'Filters', count > 0, <ListFilter {...icon} />)}
                    groups={[{ label: 'Marks', kind: 'many', choices: flags }, ...starGroups, ...typeGroups, ...moreGroups]}
                />
            ) : (
                <>
                    <ChoiceMenu label="Stars" trigger={trigger(starsName, stars.mode !== 'any', undefined, 'Stars')} groups={starGroups} />
                    {flags.map(flag => (
                        <Button
                            key={flag.label}
                            kind="quiet"
                            size="small"
                            aria-pressed={flag.checked}
                            className={flag.checked ? styles.active : undefined}
                            onClick={flag.onSelect}
                        >
                            {flag.label}
                            <span className={styles.count}>{flag.count}</span>
                        </Button>
                    ))}
                    <ChoiceMenu
                        label="Type"
                        trigger={trigger(filters.type === 'any' ? 'Type' : typeGroups[0].choices.find(c => c.checked)!.label, filters.type !== 'any', undefined, 'Type')}
                        groups={typeGroups}
                    />
                    <ChoiceMenu label="More filters" trigger={trigger(moreCount > 0 ? `More (${moreCount})` : 'More', moreCount > 0)} groups={moreGroups} />
                </>
            )}
            {filters.run.length > 0 && (
                <Button kind="quiet" size="small" className={styles.active} aria-pressed onClick={() => onChange({ run: [] })}>
                    {runName}
                </Button>
            )}
            {count > 0 && (
                <IconButton label="Clear filters" icon={<X {...icon} />} onClick={() => onClear()} />
            )}
            <div className={styles.space} />
            <ChoiceMenu
                label="Order"
                trigger={trigger(reading && order === 'time' ? 'Reading dates' : ORDER_NAMES[order], false, <ArrowDownUp {...icon} />, 'Order')}
                groups={orderGroups}
            />
        </div>
    );
}
