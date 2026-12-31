import type {ReactElement} from 'react';
import {Menu} from '@base-ui/react/menu';
import {Check} from 'lucide-react';
import menu from '../Menu/Menu.module.css';
import styles from './ChoiceMenu.module.css';

/** One choice of a menu. */
export interface Choice {
    label: string;
    /** How many there would be, shown beside the label. */
    count?: number;
    checked: boolean;
    onSelect: () => void;
}

/** Choices that belong together. Of "one" group exactly one choice is checked. */
export interface ChoiceGroup {
    /** The heading, '' for none. */
    label: string;
    kind: 'one' | 'many';
    choices: Choice[];
}

interface ChoiceMenuProps {
    /** Names the menu for screen readers. */
    label: string;
    /** The button that opens the menu. */
    trigger: ReactElement<Record<string, unknown>>;
    groups: ChoiceGroup[];
}

/**
 * A menu of settings below a button. Like Menu it keeps the keys typed in it from
 * reaching the window. It stays open after a choice of a "many" group.
 */
export function ChoiceMenu({label, trigger, groups}: ChoiceMenuProps) {
    // A choice that would show nothing is dimmed, and can still be taken.
    const look = (choice: Choice) => `${menu.item} ${choice.count === 0 && !choice.checked ? styles.none : ''}`;
    const line = (choice: Choice) => (
        <>
            <span className={menu.icon}>{choice.checked && <Check size={14} strokeWidth={2} aria-hidden="true" />}</span>
            <span className={menu.label}>{choice.label}</span>
            {choice.count !== undefined && <span className={styles.count}>{choice.count}</span>}
        </>
    );
    return (
        <Menu.Root>
            <Menu.Trigger render={trigger} />
            <Menu.Portal>
                <Menu.Positioner className={menu.positioner} align="start" sideOffset={4}>
                    <Menu.Popup className={`${menu.popup} ${styles.popup}`} aria-label={label}>
                        {groups.map(group => {
                            const heading = group.label && <Menu.GroupLabel className={styles.heading}>{group.label}</Menu.GroupLabel>;
                            if (group.kind === 'one') {
                                return (
                                    <Menu.Group key={group.label}>
                                        {heading}
                                        <Menu.RadioGroup
                                            aria-label={group.label}
                                            value={group.choices.findIndex(c => c.checked)}
                                            onValueChange={(index: number) => group.choices[index]?.onSelect()}
                                        >
                                            {group.choices.map((choice, index) => (
                                                <Menu.RadioItem key={choice.label} value={index} className={look(choice)} label={choice.label} closeOnClick>
                                                    {line(choice)}
                                                </Menu.RadioItem>
                                            ))}
                                        </Menu.RadioGroup>
                                    </Menu.Group>
                                );
                            }
                            return (
                                <Menu.Group key={group.label}>
                                    {heading}
                                    {group.choices.map(choice => (
                                        <Menu.CheckboxItem
                                            key={choice.label}
                                            checked={choice.checked}
                                            onCheckedChange={() => choice.onSelect()}
                                            className={look(choice)}
                                            label={choice.label}
                                        >
                                            {line(choice)}
                                        </Menu.CheckboxItem>
                                    ))}
                                </Menu.Group>
                            );
                        })}
                    </Menu.Popup>
                </Menu.Positioner>
            </Menu.Portal>
        </Menu.Root>
    );
}
