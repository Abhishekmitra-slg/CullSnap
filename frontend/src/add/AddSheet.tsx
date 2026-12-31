import { useState } from 'react';
import { Dialog } from '../ui/Dialog/Dialog';
import { Tabs } from '../ui/Tabs/Tabs';
import { CloudTab } from './CloudTab';
import { DeviceTab } from './DeviceTab';
import { FolderTab } from './FolderTab';
import styles from './add.module.css';

export type AddTab = 'folder' | 'device' | 'cloud';

interface AddSheetProps {
    initialTab: AddTab;
    /** The system, as Go names it. */
    os: string;
    importing: boolean;
    downloading: boolean;
    onChooseFolder: () => void;
    onImport: (serial: string) => void;
    onDownload: (providerID: string, albumID: string, albumTitle: string) => void;
    onClose: () => void;
}

/** The one place to add photos from. It closes as soon as something has started. */
export function AddSheet(props: AddSheetProps) {
    const [tab, setTab] = useState<AddTab>(props.initialTab);
    // A tab loads when it is first shown, and keeps what it has after that.
    const [seen, setSeen] = useState<ReadonlySet<AddTab>>(new Set([props.initialTab]));
    const select = (value: string) => {
        setTab(value as AddTab);
        setSeen(before => new Set(before).add(value as AddTab));
    };
    const started = <A extends unknown[]>(start: (...args: A) => void) => (...args: A) => {
        start(...args);
        props.onClose();
    };
    // The tab that was asked for is always there, also while the system is not
    // known yet or could not be found out.
    const devices = props.initialTab === 'device' || ['darwin', 'windows', 'linux'].includes(props.os);

    return (
        <Dialog title="Add photos" onClose={props.onClose}>
            <div className={styles.sheet}>
                <Tabs label="Where the photos are" value={tab} onChange={select} tabs={[
                    { value: 'folder', label: 'Folder', content: <FolderTab onChooseFolder={started(props.onChooseFolder)} /> },
                    ...(devices ? [{
                        value: 'device', label: 'Device',
                        content: seen.has('device') && <DeviceTab os={props.os} importing={props.importing} onImport={started(props.onImport)} />,
                    }] : []),
                    {
                        value: 'cloud', label: 'Cloud',
                        content: seen.has('cloud') && <CloudTab downloading={props.downloading} onDownload={started(props.onDownload)} />,
                    },
                ]} />
            </div>
        </Dialog>
    );
}
