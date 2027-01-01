import type { ReactNode, RefObject } from 'react';
import { Autocomplete } from '@base-ui/react/autocomplete';
import styles from './Combobox.module.css';

/** One line of the list. */
export interface ComboboxItem {
    id: string;
    label: string;
    /** Shown at the end of the line, such as the kind of thing it is or its key. */
    hint?: ReactNode;
}

export interface ComboboxProps<Item extends ComboboxItem> {
    /** Names the text box for a screen reader. */
    label: string;
    value: string;
    onValueChange: (value: string) => void;
    /** What matches the text, best first. The list shows exactly these. */
    items: readonly Item[];
    onSelect: (item: Item) => void;
    /** Shown in place of an empty list. */
    empty: string;
    inputRef?: RefObject<HTMLInputElement | null>;
}

/**
 * A text box with a list below it that is always open. The arrows move through
 * the list while the text keeps the focus, and Enter takes the marked line. It
 * does no matching of its own, so that the caller decides the order.
 */
export function Combobox<Item extends ComboboxItem>({ label, value, onValueChange, items, onSelect, empty, inputRef }: ComboboxProps<Item>) {
    return (
        <Autocomplete.Root
            inline
            open
            autoHighlight="always"
            keepHighlight
            filter={null}
            items={items}
            value={value}
            // Taking a line would put its text into the box.
            onValueChange={(next, details) => { if (details.reason !== 'item-press') onValueChange(next); }}
            itemToStringValue={(item: Item) => item.label}
        >
            <Autocomplete.Input ref={inputRef} className={styles.input} aria-label={label} placeholder={label} />
            <Autocomplete.Empty className={styles.empty}>{items.length === 0 ? empty : null}</Autocomplete.Empty>
            <Autocomplete.List className={styles.list}>
                {(item: Item) => (
                    <Autocomplete.Item key={item.id} value={item} className={styles.item} onClick={() => onSelect(item)}>
                        <span className={styles.label}>{item.label}</span>
                        {item.hint && <span className={styles.hint}>{item.hint}</span>}
                    </Autocomplete.Item>
                )}
            </Autocomplete.List>
        </Autocomplete.Root>
    );
}
