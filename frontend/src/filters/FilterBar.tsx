import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { ArrowDownUp, ChevronDown, ListFilter, X } from 'lucide-react';
import { Button } from '../ui/Button/Button';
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
}

// The room the chips need side by side. With less they are in one menu.
const CHIPS_NEED = 460;

const ORDER_NAMES: Record<Order, string> = { time: 'Capture time', name: 'Name', stars: 'Stars', score: 'AI score' };
const SCORES = [0, 50, 70, 85];
const icon = { size: 14, strokeWidth: 1.5 };

/** The chips that say which photos are shown, and in which order. */
export function FilterBar({ filters, counts, onChange, onClear, order, onOrder, reading, people }: FilterBarProps) {
    const ref = useRef<HTMLDivElement>(null);
    const [narrow, setNarrow] = useState(false);
    useLayoutEffect(() => {
        const bar = ref.current;
        if (!bar) return;
        const observer = new ResizeObserver(() => setNarrow(bar.clientWidth > 0 && bar.clientWidth < CHIPS_NEED));
        observer.observe(bar);
        return () => observer.disconnect();
    }, []);

    const { stars } = filters;
    const starMode = (mode: 'atLeast' | 'exactly', n: number) => stars.mode === mode && stars.stars === n;
    const starGroups: ChoiceGroup[] = [{
        label: 'Stars',
        kind: 'one',
        choices: [
            { label: 'Any stars', checked: stars.mode === 'any', onSelect: () => onChange({ stars: { mode: 'any' } }) },
            ...[1, 2, 3, 4, 5].map(n => ({
                label: `${n} or more`, count: counts.atLeast[n - 1], checked: starMode('atLeast', n),
                onSelect: () => onChange({ stars: { mode: 'atLeast', stars: n } }),
            })),
            ...[1, 2, 3, 4, 5].map(n => ({
                label: `Exactly ${n}`, count: counts.exactly[n - 1], checked: starMode('exactly', n),
                onSelect: () => onChange({ stars: { mode: 'exactly', stars: n } }),
            })),
            { label: 'No stars', count: counts.noStars, checked: stars.mode === 'none', onSelect: () => onChange({ stars: { mode: 'none' } }) },
        ],
    }];
    const flags = (['picked', 'unreviewed'] as const).map(flag => ({
        label: flag === 'picked' ? 'Picked' : 'Unreviewed',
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
    const orderGroups: ChoiceGroup[] = [{
        label: 'Order',
        kind: 'one',
        choices: (Object.keys(ORDER_NAMES) as Order[]).map(o => ({
            label: ORDER_NAMES[o], checked: order === o, onSelect: () => onOrder(o),
        })),
    }];

    const moreCount = [filters.exported, filters.hasFaces, filters.minScore > 0].filter(Boolean).length + filters.people.length;
    const count = moreCount + [stars.mode !== 'any', filters.flag !== 'any', filters.type !== 'any'].filter(Boolean).length;
    const starsName = stars.mode === 'any' ? 'Stars'
        : stars.mode === 'none' ? 'No stars'
            : `${stars.mode === 'atLeast' ? '≥ ' : ''}${stars.stars} ★`;

    const trigger = (label: string, active: boolean, start?: ReactNode) => (
        <Button kind="quiet" size="small" className={active ? styles.active : undefined} icon={start}>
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
                    <ChoiceMenu label="Stars" trigger={trigger(starsName, stars.mode !== 'any')} groups={starGroups} />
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
                        trigger={trigger(filters.type === 'any' ? 'Type' : typeGroups[0].choices.find(c => c.checked)!.label, filters.type !== 'any')}
                        groups={typeGroups}
                    />
                    <ChoiceMenu label="More filters" trigger={trigger(moreCount > 0 ? `More (${moreCount})` : 'More', moreCount > 0)} groups={moreGroups} />
                </>
            )}
            {count > 0 && (
                <Button kind="quiet" size="small" icon={<X {...icon} />} onClick={() => onClear()} aria-label="Clear filters" title="Clear filters" />
            )}
            <div className={styles.space} />
            <ChoiceMenu
                label="Order"
                trigger={trigger(reading && order === 'time' ? 'Reading dates' : ORDER_NAMES[order], false, <ArrowDownUp {...icon} />)}
                groups={orderGroups}
            />
        </div>
    );
}
