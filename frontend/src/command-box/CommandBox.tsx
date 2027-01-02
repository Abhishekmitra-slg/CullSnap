import { useEffect, useMemo, useRef, useState } from 'react';
import { useProgramsOffered } from '../connect/useProgramsOffered';
import { useAssistants } from '../settings/useAssistants';
import { GetRecentShoots } from '../../wailsjs/go/app/App';
import { COMMANDS, type Command, type Need } from '../commands';
import { PAGES } from '../guide/pages';
import { reportError } from '../errorLog';
import { baseName } from '../paths';
import { SETTINGS, SECTIONS, type Setting, type SectionId } from '../settings/settings';
import { Combobox, type ComboboxItem } from '../ui/Combobox/Combobox';
import { Dialog } from '../ui/Dialog/Dialog';
import { Kbd } from '../ui/Kbd/Kbd';
import styles from './CommandBox.module.css';
import { match, prepare } from './match';

/** More than anyone reads through: typing one more letter is faster. */
const LIMIT = 50;

interface Entry extends ComboboxItem {
    words?: string;
    run: () => void;
}

export interface CommandBoxProps {
    /** What there is to act on. A command that needs what is missing is not listed. */
    has: Record<Need, boolean>;
    /** What each command does, by id. A command without an entry is not listed. */
    run: Partial<Record<string, () => void>>;
    /** What the window can do that has no key, such as moving the rejects. */
    more: { id: string; title: string; words?: string; run: () => void }[];
    people: { id: number; label: string }[];
    onPerson: (id: number) => void;
    /** The photos the list shows, one for a RAW and JPEG pair. */
    files: { path: string; name: string }[];
    /** Whether the settings that only a Mac has are there. */
    mac: boolean;
    onFile: (path: string) => void;
    onSetting: (section: SectionId, title: string) => void;
    onFolder: (path: string) => void;
    onGuide: (page: string) => void;
    onClose: () => void;
}

/**
 * Cmd or Ctrl with K: any command, setting, person, recent folder or photo by
 * name. It only starts things: what moves or deletes files opens its dialog.
 */
export function CommandBox({ has, run, more, people, onPerson, files, mac, onFile, onSetting, onFolder, onGuide, onClose }: CommandBoxProps) {
    const [query, setQuery] = useState('');
    const input = useRef<HTMLInputElement>(null);
    const [recent, setRecent] = useState<{ path: string; name: string }[]>([]);
    // The list of recent folders comes from the database: no drive is asked whether they are there.
    useEffect(() => {
        GetRecentShoots()
            .then(list => setRecent((list || []).map(shoot => ({ path: shoot.path, name: baseName(shoot.path) }))))
            .catch((e: unknown) => reportError('command box', e));
    }, []);

    const hasAssistants = useAssistants() !== null;
    const hasPrograms = useProgramsOffered() !== null;

    const commands = prepare([
        ...COMMANDS.filter((c: Command) => run[c.id] && (!c.needs || has[c.needs])).map((c): Entry => ({
            id: c.id, label: c.title, words: `${c.group} ${c.words?.join(' ') ?? ''}`,
            hint: (c.keys ?? c.menuKeys) && <Kbd keys={(c.keys ?? c.menuKeys)![0]} />, run: run[c.id]!,
        })),
        ...more.map(m => ({ id: m.id, label: m.title, words: m.words, run: m.run })),
    ]);
    const rest = useMemo(() => prepare<Entry>([
        ...(SETTINGS as readonly Setting[]).filter(s => (mac || !s.macOnly) && (s.id !== 'assistants' || hasAssistants)
            && (s.id !== 'connectedPrograms' || hasPrograms)).map(s => ({
            id: `setting.${s.id}`, label: s.title, words: `setting ${s.words ?? ''} ${s.help ?? ''}`,
            hint: `Settings, ${SECTIONS.find(section => section.id === s.section)?.title}`,
            run: () => onSetting(s.section, s.title),
        })),
        ...PAGES.map(page => ({
            id: `guide.${page.id}`, label: page.title, words: `guide help how to ${page.summary} ${page.words ?? ''}`,
            hint: 'Guide', run: () => onGuide(page.id),
        })),
        ...people.map(p => ({ id: `person.${p.id}`, label: p.label, words: 'person show', hint: 'Person', run: () => onPerson(p.id) })),
        ...recent.map(f => ({ id: `folder.${f.path}`, label: f.name, words: 'folder open recent', hint: <span className={styles.path} title={f.path}>{f.path}</span>, run: () => onFolder(f.path) })),
        ...files.map(f => ({ id: `file.${f.path}`, label: f.name, hint: 'Photo', run: () => onFile(f.path) })),
    ]), [people, recent, files, mac, hasAssistants, hasPrograms, onSetting, onPerson, onFolder, onGuide, onFile]);

    const found = match(commands, query, LIMIT);
    // With nothing typed the box lists what can be done.
    const items = query.trim() ? found.concat(match(rest, query, LIMIT - found.length)) : found;

    return (
        <Dialog guide="commands" title="Commands" onClose={onClose} initialFocus={input}>
            <Combobox
                label="Search commands, settings, the guide, people, folders and photos"
                value={query}
                onValueChange={setQuery}
                items={items}
                empty="Nothing found."
                inputRef={input}
                onSelect={item => {
                    onClose();
                    // After the box has given the focus back, so that a dialog the
                    // command opens keeps its own.
                    setTimeout(item.run, 0);
                }}
            />
        </Dialog>
    );
}
