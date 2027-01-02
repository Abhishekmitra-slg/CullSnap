import { useRef } from 'react';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import { sum, type ExportSheetState, type ExportWhat, type FileSwitch, type Switch } from './useExportSheet';
import styles from './ExportSheet.module.css';

interface ExportSheetProps {
    sheet: ExportSheetState;
    onChoose: (what: ExportWhat) => void;
    onRename: (folderName: string) => void;
    onChooseDestination: () => void;
    onSwitch: (which: Switch, on: boolean) => void;
    onConfirm: () => void;
    onClose: () => void;
}

const WHAT: Record<ExportWhat, string> = { picked: 'picked', selected: 'selected', shown: 'shown' };

const SWITCHES: Array<{ which: FileSwitch; label: string }> = [
    { which: 'sidecars', label: '.xmp files' },
    { which: 'liveVideo', label: 'Live Photo videos' },
    { which: 'raw', label: 'RAW files of picked JPEG or HEIC photos' },
];

const items = (count: number, one: string) => `${count} ${count === 1 ? one : `${one}s`}`;

export function sizeText(bytes: number): string {
    if (bytes >= 1e9) return `${(bytes / 1e9).toFixed(1)} GB`;
    return `${Math.max(1, Math.round(bytes / 1e6))} MB`;
}

// Picks stay after an export, so the others have to be offered beside them: to
// export something else must not mean taking picks back first.
function What({ sheet, onChoose }: Pick<ExportSheetProps, 'sheet' | 'onChoose'>) {
    const { picked, selected, shown } = sheet.choices;
    const all: Array<[ExportWhat, number]> = [['picked', picked.length], ['selected', selected.length], ['shown', shown.length]];
    const offered = all.filter(([, count]) => count > 0);
    if (picked.length > 0 && offered.length === 1) return <p>{items(picked.length, 'picked photo')}</p>;
    return (
        <>
            <p>{picked.length > 0 ? 'Export:' : 'No photos are picked. Export:'}</p>
            {offered.map(([what, count]) => (
                <label key={what} className={styles.choice}>
                    <input type="radio" name="export-what" checked={sheet.what === what} onChange={() => onChoose(what)} />
                    {what === 'selected' && sheet.chosenBy ? `Chosen by ${sheet.chosenBy} (${count})` : items(count, `${WHAT[what]} photo`)}
                </label>
            ))}
        </>
    );
}

function Sum({ sheet }: { sheet: ExportSheetState }) {
    if (sheet.countFailed) return <p className={styles.note}>The files could not be counted. You can still export.</p>;
    if (!sheet.estimate) return <p className={styles.note}>{sheet.what ? 'Counting files…' : 'Choose what to export.'}</p>;
    const { files, bytes } = sum(sheet.estimate.total);
    const free = sheet.place?.freeBytes ?? -1;
    const rawLeft = sheet.options.raw ? 0 : sheet.estimate.kinds.raw;
    return (
        <>
            <p>
                {items(files, 'file')}, {sizeText(bytes)}
                {free >= 0 && <span className={styles.note}> · {sizeText(free)} free</span>}
            </p>
            {rawLeft > 0 && <p className={styles.note}>{items(rawLeft, 'RAW file')} of these photos {rawLeft === 1 ? 'stays' : 'stay'} behind.</p>}
            {free >= 0 && bytes > free && (
                <p role="alert" className={styles.warning}>This may not fit on the drive. You can still export.</p>
            )}
        </>
    );
}

export function ExportSheet({ sheet, onChoose, onRename, onChooseDestination, onSwitch, onConfirm, onClose }: ExportSheetProps) {
    const name = useRef<HTMLInputElement>(null);
    return (
        <Dialog
            askedBy={sheet.chosenBy}
            guide="export"
            title="Export"
            onClose={onClose}
            initialFocus={name}
            footer={(
                <>
                    <Button onClick={onClose}>Cancel</Button>
                    <Button kind="primary" disabled={!sheet.ready} onClick={onConfirm}>Export</Button>
                </>
            )}
        >
            <div className={styles.sheet}>
                <section aria-label="What">
                    <What sheet={sheet} onChoose={onChoose} />
                </section>
                <section aria-label="Where">
                    <div className={styles.destination}>
                        <span className={styles.path}>{sheet.destination || 'No destination chosen yet'}</span>
                        <Button size="small" onClick={onChooseDestination}>{sheet.destination ? 'Change…' : 'Choose…'}</Button>
                    </div>
                    {sheet.place?.missing && (
                        <p role="alert" className={styles.warning}>This folder can’t be found. Choose another one.</p>
                    )}
                    <label className={styles.field}>
                        New folder
                        <input
                            ref={name}
                            className={styles.name}
                            aria-label="Folder name"
                            type="text"
                            value={sheet.folderName}
                            onChange={e => onRename(e.target.value)}
                            onKeyDown={e => { if (e.key === 'Enter') onConfirm(); }}
                        />
                    </label>
                    {sheet.place?.folderExists && <p className={styles.note}>Files are added, nothing is replaced.</p>}
                </section>
                <fieldset className={styles.included}>
                    <legend>Included</legend>
                    {SWITCHES.map(({ which, label }) => (
                        <label key={which} className={styles.choice}>
                            <input type="checkbox" checked={sheet.options[which]} onChange={e => onSwitch(which, e.target.checked)} />
                            {label}
                            {sheet.estimate && <span className={styles.note}>{sheet.estimate.kinds[which]}</span>}
                        </label>
                    ))}
                </fieldset>
                <fieldset className={styles.included}>
                    <legend>Names</legend>
                    <label className={styles.choice}>
                        <input type="checkbox" checked={sheet.options.datePrefix} onChange={e => onSwitch('datePrefix', e.target.checked)} />
                        Put the date taken first
                        <span className={styles.note}>2026-05-01_IMG_1234.JPG</span>
                    </label>
                </fieldset>
                <section aria-label="Sum">
                    <Sum sheet={sheet} />
                </section>
            </div>
        </Dialog>
    );
}
