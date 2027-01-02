import {memo, type ReactNode} from 'react';
import {BrowserOpenURL} from '../../wailsjs/runtime/runtime';
import {type Block, type Inline, parse} from './parseMarkdown';
import {WithPhotos} from './photoChips';
import styles from './assistant.module.css';

function draw(nodes: Inline[]): ReactNode {
    return nodes.map((node, i) => {
        switch (node.kind) {
            case 'text': return <WithPhotos key={i} text={node.text} />;
            case 'code': return <code key={i}>{node.text}</code>;
            case 'bold': return <strong key={i}>{draw(node.children)}</strong>;
            case 'italic': return <em key={i}>{draw(node.children)}</em>;
            // The whole address is always in view, so that a label can't hide
            // where a click leads. It is a button: the app's window never leaves.
            case 'link': return (
                <span key={i}>
                    {node.children.length > 0 && <>{draw(node.children)} (</>}
                    <button type="button" className={styles.link} onClick={() => BrowserOpenURL(node.address)}>{node.address}</button>
                    {node.children.length > 0 && ')'}
                </span>
            );
        }
    });
}

function block(b: Block, i: number): ReactNode {
    switch (b.kind) {
        case 'paragraph': return <p key={i}>{draw(b.children)}</p>;
        case 'heading': return <p key={i} className={styles.heading}>{draw(b.children)}</p>;
        // Code and tables scroll sideways, so the keyboard must reach them.
        // eslint-disable-next-line jsx-a11y-x/no-noninteractive-tabindex
        case 'code': return <pre key={i} tabIndex={0}><code>{b.text}</code></pre>;
        case 'list': {
            const items = b.items.map((item, j) => <li key={j} data-indent={item.indent}>{draw(item.children)}</li>);
            return b.ordered ? <ol key={i} start={b.start}>{items}</ol> : <ul key={i}>{items}</ul>;
        }
        case 'table': return (
            // Scrolls sideways in its own box; focusable, so that the keyboard can.
            // eslint-disable-next-line jsx-a11y-x/no-noninteractive-tabindex
            <div key={i} className={styles.table} tabIndex={0} role="group" aria-label="Table">
                <table>
                    <thead><tr>{b.head.map((cell, j) => <th key={j}>{draw(cell)}</th>)}</tr></thead>
                    <tbody>{b.rows.map((row, k) => <tr key={k}>{row.map((cell, j) => <td key={j}>{draw(cell)}</td>)}</tr>)}</tbody>
                </table>
            </div>
        );
    }
}

/** An assistant's words. No HTML and no pictures come of them. */
export const Markdown = memo(function Markdown({text}: {text: string}) {
    return <div className={styles.markdown}>{parse(text).map(block)}</div>;
});
