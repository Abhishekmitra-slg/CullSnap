import { Fragment } from 'react';
import type { CommandGroup, KeyRow } from '../commands';
import { Kbd } from '../ui/Kbd/Kbd';
import styles from './ShortcutSheet.module.css';

const TITLES: Record<CommandGroup, string> = {
    Photo: 'Marks', Go: 'Moving and selecting', View: 'View', Shoot: 'Shoot', App: 'CullSnap',
};

/** Rows of keys under the name of their group. */
export function KeyTable({ groups }: { groups: { group: CommandGroup; rows: KeyRow[] }[] }) {
    return (
        <table className={styles.table}>
            {groups.filter(g => g.rows.length > 0).map(({ group, rows }) => (
                <tbody key={group}>
                    <tr><th colSpan={2} scope="colgroup">{TITLES[group]}</th></tr>
                    {rows.map(row => (
                        <tr key={row.what}>
                            <td className={styles.keys}>
                                {row.keys.map(keys => <Fragment key={keys}><Kbd keys={keys} />{' '}</Fragment>)}
                            </td>
                            <td>{row.what}</td>
                        </tr>
                    ))}
                </tbody>
            ))}
        </table>
    );
}
