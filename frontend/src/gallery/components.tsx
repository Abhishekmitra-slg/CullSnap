// Every base component in each state, for the interface tests.
import {StrictMode, useState} from 'react';
import {createRoot} from 'react-dom/client';
import {FolderOpen, Settings, Trash2} from 'lucide-react';
import '@fontsource-variable/inter/wght.css';
import '../index.css';
import {AlertDialog} from '../ui/AlertDialog/AlertDialog';
import {Button} from '../ui/Button/Button';
import {Dialog} from '../ui/Dialog/Dialog';
import {IconButton} from '../ui/IconButton/IconButton';
import {Kbd} from '../ui/Kbd/Kbd';
import {Menu} from '../ui/Menu/Menu';
import {Progress} from '../ui/Progress/Progress';
import {Select} from '../ui/Select/Select';
import {toast} from '../ui/Toast/toast';
import {ToastRegion} from '../ui/Toast/ToastRegion';

const row = {display: 'flex', gap: 'var(--space-3)', alignItems: 'center', marginBottom: 'var(--space-4)'} as const;
const icon = (Icon: typeof Settings) => <Icon size={16} strokeWidth={1.5} />;

function showToasts() {
    toast.show({title: 'Copying photos', duration: 0});
    toast.show({title: 'Exported 3 photos', detail: 'To the Desktop', kind: 'success', duration: 0, action: {label: 'Show', onClick: () => {}}});
    toast.show({title: 'Could not export', detail: 'The disk is full.', kind: 'error'});
}

function Components() {
    const [open, setOpen] = useState<'dialog' | 'alert' | null>(null);
    const close = () => setOpen(null);
    return (
        <main style={{padding: 'var(--space-6)', overflow: 'auto'}}>
            <h1>Base components</h1>
            {(['medium', 'small'] as const).map(size => (
                <div style={row} key={size}>
                    <Button size={size} kind="primary">Primary</Button>
                    <Button size={size} icon={icon(FolderOpen)}>Plain</Button>
                    <Button size={size} kind="quiet" shortcut="p">Quiet</Button>
                    <Button size={size} kind="danger">Danger</Button>
                    <Button size={size} disabled>Disabled</Button>
                    <Button size={size} busy>Busy</Button>
                </div>
            ))}
            <div style={row}>
                <IconButton label="Settings" icon={icon(Settings)} shortcut="mod+," />
                <IconButton label="Inspector" icon={icon(FolderOpen)} pressed />
                <IconButton label="Delete" icon={icon(Trash2)} disabled />
                <Kbd keys="mod+k" />
                <Kbd keys="shift+mod+z" />
            </div>
            <div style={{width: 320, marginBottom: 'var(--space-4)'}}>
                <Progress label="Exporting 3 of 12" value={3} max={12} />
                <Progress label="Looking for photos" />
            </div>
            <div style={{width: 240, marginBottom: 'var(--space-4)'}}>
                <Select label="Theme" value="dark" onChange={() => {}}
                    options={[{value: 'dark', label: 'Dark'}, {value: 'light', label: 'Light'}]} />
            </div>
            <div style={row}>
                <Button onClick={() => setOpen('dialog')}>Open dialog</Button>
                <Button onClick={() => setOpen('alert')}>Open question</Button>
                <Menu label="Photo" trigger={<Button>Open menu</Button>} items={[
                    {label: 'Open folder', icon: icon(FolderOpen), shortcut: 'mod+o', onSelect: () => {}},
                    {label: 'Settings', icon: icon(Settings), onSelect: () => {}, disabled: true},
                    {label: 'Move to trash', icon: icon(Trash2), onSelect: () => {}, danger: true},
                ]} />
                <Button onClick={showToasts}>Show toasts</Button>
                <Button onClick={() => toast.show({title: 'Saved'})}>Show a short toast</Button>
            </div>
            {open === 'dialog' && (
                <Dialog title="Export photos" description="3 photos are picked." onClose={close}
                    footer={<><Button onClick={close}>Cancel</Button><Button kind="primary" onClick={close}>Export</Button></>}>
                    <p>The originals stay where they are.</p>
                </Dialog>
            )}
            {open === 'alert' && (
                <AlertDialog title="Move 3 files?" description="They go to a folder beside the originals."
                    confirmLabel="Move" onConfirm={close} onClose={close} />
            )}
            <ToastRegion />
        </main>
    );
}

/** Shows the page of base components in the given theme. */
export function showComponents(theme: string): void {
    document.documentElement.dataset.theme = theme;
    createRoot(document.getElementById('root')!).render(<StrictMode><Components /></StrictMode>);
}
