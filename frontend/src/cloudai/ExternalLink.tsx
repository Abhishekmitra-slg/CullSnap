import type {ReactNode} from 'react';
import {BrowserOpenURL} from '../../wailsjs/runtime/runtime';
import styles from './cloudai.module.css';

/** A page of the web, opened in the person's browser and not in the app's window. */
export function ExternalLink({href, children}: {href: string; children: ReactNode}) {
    return (
        <a className={styles.link} href={href} onClick={event => { event.preventDefault(); BrowserOpenURL(href); }}>
            {children}
        </a>
    );
}
