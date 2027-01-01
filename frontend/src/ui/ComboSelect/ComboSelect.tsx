import {useState} from 'react';
import {Combobox as Base} from '@base-ui/react/combobox';
import {Check, ChevronDown, ChevronRight} from 'lucide-react';
import styles from './ComboSelect.module.css';

/** One choice of a ComboSelect. */
export interface ComboSelectOption {
    value: string;
    label: string;
    /** A few words after the label. */
    note?: string;
    /** Shown at the right edge, such as a price. */
    detail?: string;
}

/** Choices that belong together, under a heading. */
export interface ComboSelectGroup {
    label: string;
    options: ComboSelectOption[];
    /** The choices are shown, and can't be chosen. */
    disabled?: boolean;
    /** Closed each time the list opens: only the heading and how many there are, until it is chosen. */
    collapsed?: boolean;
}

/** The last line of the list, which does something other than choosing from it. */
export interface ComboSelectAction {
    label: string;
    /** Gets the text in the filter field. The list has closed by then. */
    onSelect: (typed: string) => void;
}

interface ComboSelectProps {
    /** Shown above the box, and names it for screen readers. */
    label: string;
    groups: ComboSelectGroup[];
    /** The chosen value, null for none. One that no group has is shown as it is. */
    value: string | null;
    onChange: (value: string) => void;
    action?: ComboSelectAction;
    /** What the box says while nothing is chosen. */
    placeholder?: string;
    /** Names the filter field, and shows in it while it is empty. */
    filterLabel?: string;
}

/** A line of the list. */
type Entry =
    | {kind: 'option'; key: string; label: string; option: ComboSelectOption; disabled: boolean}
    | {kind: 'toggle'; key: string; label: string; count: number; open: boolean}
    | {kind: 'action'; key: string; label: string};

interface Section {
    /** Unique among the sections. */
    id: string;
    /** The heading, '' for none. */
    heading: string;
    /** Names a section that has a switch in place of a heading. */
    name?: string;
    items: Entry[];
}

const optionEntry = (option: ComboSelectOption, disabled = false): Entry =>
    ({kind: 'option', key: `option:${option.value}`, label: option.label, option, disabled});

/**
 * A box that opens a list with a field to filter it, for a long list to choose
 * one thing from. The focus stays in the field while the arrows move in the list.
 */
export function ComboSelect({label, groups, value, onChange, action, placeholder = 'Choose…', filterLabel = 'Filter'}: ComboSelectProps) {
    const [open, setOpen] = useState(false);
    const [query, setQuery] = useState('');
    // The headings of the closed groups that the person has opened.
    const [opened, setOpened] = useState<string[]>([]);
    const {contains} = Base.useFilter();

    const changeOpen = (next: boolean) => {
        setOpen(next);
        if (!next) {
            setQuery('');
            setOpened([]);
        }
    };

    const typed = query.trim();
    let matches = 0;
    const sections: Section[] = [];
    for (const group of groups) {
        const found = group.options.filter(o => !typed || contains(o.label, typed) || contains(o.value, typed));
        if (found.length === 0) continue;
        matches += found.length;
        const entries = found.map(o => optionEntry(o, group.disabled));
        if (!group.collapsed) {
            sections.push({id: `group:${group.label}`, heading: group.label, items: entries});
            continue;
        }
        const isOpen = opened.includes(group.label);
        const toggle: Entry = {kind: 'toggle', key: `toggle:${group.label}`, label: group.label, count: found.length, open: isOpen};
        sections.push({id: `group:${group.label}`, heading: '', name: group.label, items: isOpen ? [toggle, ...entries] : [toggle]});
    }
    if (action) sections.push({id: 'action', heading: '', items: [{kind: 'action', key: 'action', label: action.label}]});

    const option = groups.flatMap(g => g.options).find(o => o.value === value);
    const selected = value === null ? null : optionEntry(option ?? {value, label: value});

    const line = (entry: Entry) => {
        if (entry.kind === 'option') {
            const {note, detail} = entry.option;
            return (
                <Base.Item key={entry.key} className={styles.item} value={entry} disabled={entry.disabled}>
                    <span className={styles.check}>
                        <Base.ItemIndicator><Check size={14} strokeWidth={2} aria-hidden="true" /></Base.ItemIndicator>
                    </span>
                    <span className={styles.text}>{entry.label}{note && <span className={styles.note}> · {note}</span>}</span>
                    {detail && <>{' '}<span className={styles.detail}>{detail}</span></>}
                </Base.Item>
            );
        }
        // Neither of the other lines is a value: what they do takes the place of choosing.
        const run = entry.kind === 'toggle'
            ? () => setOpened(now => entry.open ? now.filter(l => l !== entry.label) : [...now, entry.label])
            : () => { changeOpen(false); action?.onSelect(typed); };
        return (
            <Base.Item
                key={entry.key}
                className={`${styles.item} ${entry.kind === 'action' ? styles.action : styles.toggle}`}
                value={entry}
                // An option of a list can't say that it is expanded, so its words do.
                aria-selected={undefined}
                onClick={event => { event.preventBaseUIHandler(); run(); }}
            >
                <span className={styles.check}>
                    {entry.kind === 'toggle' && (entry.open
                        ? <ChevronDown size={14} strokeWidth={1.5} aria-hidden="true" />
                        : <ChevronRight size={14} strokeWidth={1.5} aria-hidden="true" />)}
                </span>
                <span className={styles.text}>
                    {entry.kind === 'toggle'
                        ? <>{entry.label} ({entry.count})<span className={styles.hidden}>, {entry.open ? 'hide' : 'show'}</span></>
                        : entry.label}
                </span>
            </Base.Item>
        );
    };

    return (
        <Base.Root
            items={sections}
            // The list is filtered above, so that the switches and the action stay.
            filter={null}
            open={open}
            onOpenChange={changeOpen}
            inputValue={query}
            onInputValueChange={setQuery}
            value={selected}
            onValueChange={(next: Entry | null) => { if (next?.kind === 'option') onChange(next.option.value); }}
            isItemEqualToValue={(a: Entry, b: Entry) => a.key === b.key}
            autoHighlight
        >
            <div className={styles.field}>
                <Base.Label className={styles.label}>{label}</Base.Label>
                <Base.Trigger className={styles.trigger}>
                    <span className={styles.value}>{option?.label ?? value ?? placeholder}</span>
                    <Base.Icon className={styles.icon}><ChevronDown size={16} strokeWidth={1.5} /></Base.Icon>
                </Base.Trigger>
            </div>
            <Base.Portal>
                <Base.Positioner className={styles.positioner} align="start" sideOffset={4} collisionPadding={8}>
                    {/* aria-modal keeps the culling keys from the photos behind (shortcuts.ts). */}
                    <Base.Popup className={styles.popup} aria-label={label} aria-modal="true">
                        <Base.Input className={styles.input} aria-label={filterLabel} placeholder={filterLabel} />
                        <Base.Status className={styles.status}>{matches === 0 ? 'No matches' : ''}</Base.Status>
                        <Base.List className={styles.list}>
                            {(section: Section) => (
                                <Base.Group key={section.id} className={styles.group} items={section.items} aria-label={section.name}>
                                    {section.heading && <Base.GroupLabel className={styles.heading}>{section.heading}</Base.GroupLabel>}
                                    <Base.Collection>{line}</Base.Collection>
                                </Base.Group>
                            )}
                        </Base.List>
                    </Base.Popup>
                </Base.Positioner>
            </Base.Portal>
        </Base.Root>
    );
}
