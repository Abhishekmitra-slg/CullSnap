import {Select as Base} from '@base-ui/react/select';
import {Check, ChevronDown} from 'lucide-react';
import styles from './Select.module.css';

export interface SelectOption<T extends string> {
    value: T;
    label: string;
}

interface SelectProps<T extends string> {
    /** Shown above the box, and names it for screen readers. */
    label: string;
    /** The label is for screen readers only, where the row beside the box says it already. */
    hideLabel?: boolean;
    options: SelectOption<T>[];
    value: T;
    onChange: (value: T) => void;
}

/**
 * A box that opens a list to choose one thing from. The web view's own select
 * element draws its list in the system's colours, whatever theme the app has.
 */
export function Select<T extends string>({label, hideLabel, options, value, onChange}: SelectProps<T>) {
    return (
        <Base.Root items={options} value={value} onValueChange={next => { if (next !== null) onChange(next as T); }}>
            <div className={styles.field}>
                <Base.Label className={hideLabel ? styles.hidden : styles.label}>{label}</Base.Label>
                <Base.Trigger className={styles.trigger}>
                    <Base.Value />
                    <Base.Icon className={styles.icon}><ChevronDown size={16} strokeWidth={1.5} /></Base.Icon>
                </Base.Trigger>
            </div>
            <Base.Portal>
                <Base.Positioner className={styles.positioner} sideOffset={4} alignItemWithTrigger={false}>
                    <Base.Popup className={styles.popup}>
                        {options.map(option => (
                            <Base.Item key={option.value} className={styles.item} value={option.value}>
                                <Base.ItemText className={styles.text}>{option.label}</Base.ItemText>
                                <Base.ItemIndicator className={styles.icon}><Check size={16} strokeWidth={1.5} /></Base.ItemIndicator>
                            </Base.Item>
                        ))}
                    </Base.Popup>
                </Base.Positioner>
            </Base.Portal>
        </Base.Root>
    );
}
