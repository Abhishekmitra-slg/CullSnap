import { useEffect, useState } from 'react';
import { Copy, RefreshCw } from 'lucide-react';
import { CheckDeviceDependencies } from '../../wailsjs/go/app/App';
import type { device } from '../../wailsjs/go/models';
import { ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { Button } from '../ui/Button/Button';
import { IconButton } from '../ui/IconButton/IconButton';
import styles from './add.module.css';

const ALL_COMMANDS = [
    { label: 'Debian/Ubuntu', command: 'sudo apt install libimobiledevice-utils usbmuxd gphoto2' },
    { label: 'Fedora/RHEL', command: 'sudo dnf install libimobiledevice-utils usbmuxd gphoto2' },
    { label: 'Arch', command: 'sudo pacman -S libimobiledevice usbmuxd gphoto2' },
    { label: 'openSUSE', command: 'sudo zypper install libimobiledevice-utils usbmuxd gphoto2' },
];

function Command({ label, command }: { label: string; command: string }) {
    const [copied, setCopied] = useState(false);
    const copy = () => {
        ClipboardSetText(command)
            .then(() => setCopied(true))
            .catch(e => console.error('[add] failed to copy the command:', e));
    };
    return (
        <li className={styles.row}>
            <span className={styles.what}>{label}</span>
            <code className={styles.command}>{command}</code>
            <IconButton label={copied ? 'Copied' : `Copy the command for ${label}`} icon={<Copy size={14} />} onClick={copy} />
        </li>
    );
}

/** The system packages that reading devices needs on Linux, while some are missing. */
export function LinuxSetup() {
    const [status, setStatus] = useState<device.DependencyStatus | null>(null);
    const [checking, setChecking] = useState(false);

    const check = () => {
        setChecking(true);
        CheckDeviceDependencies()
            .then(setStatus)
            .catch(e => console.error('[add] failed to check for packages:', e))
            .finally(() => setChecking(false));
    };
    useEffect(check, []);

    if (!status?.missingPackages?.length) return null;
    const commands = status.installCommand
        ? [{ label: status.distroName || 'This system', command: status.installCommand }]
        : ALL_COMMANDS;
    return (
        <section className={styles.box} aria-labelledby="add-setup">
            <h3 id="add-setup" className={styles.heading}>Device import setup</h3>
            <p>CullSnap needs a few system packages to talk to your device.</p>
            <ul className={styles.list}>
                {commands.map(c => <Command key={c.label} {...c} />)}
            </ul>
            <Button size="small" busy={checking} icon={<RefreshCw size={14} />} onClick={check}>Check again</Button>
        </section>
    );
}
