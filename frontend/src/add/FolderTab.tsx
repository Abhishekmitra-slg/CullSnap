import { FolderOpen } from 'lucide-react';
import { Button } from '../ui/Button/Button';
import styles from './add.module.css';

/** Opening a folder that is on this computer already. */
export function FolderTab({ onChooseFolder }: { onChooseFolder: () => void }) {
    return (
        <div className={styles.tab}>
            <p>Open a folder of photos on this computer, a memory card or a drive.</p>
            <p className={styles.note}>The photos stay where they are. You can also drop a folder on the window.</p>
            <Button className={styles.choose} kind="primary" icon={<FolderOpen size={16} strokeWidth={1.5} />} onClick={onChooseFolder}>
                Open Folder
            </Button>
        </div>
    );
}
