import { useRef, useState } from 'react';
import { keyRows, type CommandGroup } from '../commands';
import { Dialog } from '../ui/Dialog/Dialog';
import { KeyTable } from './KeyTable';
import { match, prepare } from './match';
import styles from './ShortcutSheet.module.css';

const ROWS = prepare(keyRows().map(row => ({ label: row.what, words: `${row.group} ${row.keys.join(' ')}`, row })));
const GROUPS: CommandGroup[] = ['Photo', 'Go', 'View', 'Shoot', 'App'];

/** The key "?": every shortcut, with a filter. */
export function ShortcutSheet({ onClose }: { onClose: () => void }) {
    const [query, setQuery] = useState('');
    const input = useRef<HTMLInputElement>(null);
    const rows = match(ROWS, query, ROWS.length).map(found => found.row);
    return (
        <Dialog guide="commands" title="Keyboard shortcuts" size="large" onClose={onClose} initialFocus={input}>
            <input
                ref={input}
                className={styles.filter}
                type="search"
                aria-label="Filter the shortcuts"
                placeholder="Filter"
                value={query}
                onChange={e => setQuery(e.target.value)}
            />
            {rows.length === 0 ? <p>No shortcut matches.</p>
                : <KeyTable groups={GROUPS.map(group => ({ group, rows: rows.filter(r => r.group === group) }))} />}
        </Dialog>
    );
}
