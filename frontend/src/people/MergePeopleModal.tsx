import { AlertDialog } from '../ui/AlertDialog/AlertDialog';
import styles from './MergePeopleModal.module.css';

interface Person {
    id: number;
    label: string;
}

interface Props {
    first: Person;
    second: Person;
    /** The people whose name can stay. With more than one, the user chooses. */
    choices: Person[];
    onMerge: (keptId: number) => void;
    onCancel: () => void;
    /** The assistant whose request opened this. */
    askedBy?: string;
}

/** Asks before two people become one, because their photos can't be told apart afterwards. */
export function MergePeopleModal({ first, second, choices, onMerge, onCancel, askedBy }: Props) {
    const [one, ...more] = choices.map(kept => ({ label: `Merge as ${kept.label}`, onConfirm: () => onMerge(kept.id) }));
    return (
        <AlertDialog
            askedBy={askedBy}
            title={`Merge ${first.label} and ${second.label}?`}
            description={<span className={styles.summary}>{choices.length > 1 && 'Choose the name to keep. '}You can undo it until the next analysis.</span>}
            danger
            confirmLabel={one.label}
            onConfirm={one.onConfirm}
            moreChoices={more}
            onClose={onCancel}
        />
    );
}
