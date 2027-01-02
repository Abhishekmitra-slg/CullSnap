import type { ReactNode } from 'react';
import { Tabs as Base } from '@base-ui/react/tabs';
import styles from './Tabs.module.css';

export interface Tab {
    value: string;
    label: string;
    content: ReactNode;
    /** A small dot beside the label: something in the tab waits. Said elsewhere in words. */
    dot?: boolean;
}

interface TabsProps {
    /** Names the row of tabs for screen readers. */
    label: string;
    tabs: Tab[];
    value: string;
    onChange: (value: string) => void;
}

/**
 * Tabs above their content. The arrow keys move between them and select. The
 * content of a tab that is not shown stays, so that it keeps what was open in it.
 */
export function Tabs({ label, tabs, value, onChange }: TabsProps) {
    return (
        <Base.Root className={styles.tabs} value={value} onValueChange={next => onChange(next as string)}>
            <Base.List className={styles.list} aria-label={label} activateOnFocus>
                {tabs.map(tab => <Base.Tab key={tab.value} className={styles.tab} value={tab.value}>
                    {tab.label}
                    {tab.dot && <span className={styles.dot} aria-hidden="true" />}
                </Base.Tab>)}
            </Base.List>
            {tabs.map(tab => (
                <Base.Panel key={tab.value} className={styles.panel} value={tab.value} keepMounted>
                    {tab.content}
                </Base.Panel>
            ))}
        </Base.Root>
    );
}
