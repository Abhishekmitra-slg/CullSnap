import { Button } from '../ui/Button/Button';
import styles from './add.module.css';

/** How to let CullSnap control Photos, after macOS has refused it. */
export function PermissionHelp({ onRetry }: { onRetry: () => void }) {
    return (
        <div className={styles.box} role="alert">
            <p>CullSnap needs permission to control Photos. To give it:</p>
            <ol>
                <li>Open <strong>System Settings</strong></li>
                <li>Go to <strong>Privacy &amp; Security → Automation</strong></li>
                <li>Find <strong>CullSnap</strong> and turn on <strong>Photos</strong></li>
                <li>Come back and try again</li>
            </ol>
            <Button size="small" onClick={onRetry}>Try again</Button>
        </div>
    );
}
