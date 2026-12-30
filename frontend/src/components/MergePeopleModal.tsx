import { createPortal } from 'react-dom';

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
}

/** Asks before two people become one, because their photos can't be told apart afterwards. */
export function MergePeopleModal({ first, second, choices, onMerge, onCancel }: Props) {
    // The AI panel has a CSS transform and hides what sticks out of it, so a dialog
    // inside it would cover the panel only.
    return createPortal(
        <div className="export-name-dialog">
            <div
                className="export-name-dialog-box"
                role="alertdialog"
                aria-modal="true"
                aria-labelledby="merge-people-title"
                aria-describedby="merge-people-summary"
            >
                <h3 id="merge-people-title">Merge {first.label} and {second.label}?</h3>
                <p id="merge-people-summary" className="export-failures-summary">
                    {choices.length > 1 && 'Choose the name to keep. '}
                    This can't be undone.
                </p>
                <div className="export-name-dialog-actions">
                    <button className="btn outline" onClick={onCancel} autoFocus>Cancel</button>
                    {choices.map(kept => (
                        <button key={kept.id} className="btn btn-gradient" onClick={() => onMerge(kept.id)}>
                            Merge as {kept.label}
                        </button>
                    ))}
                </div>
            </div>
        </div>,
        document.body,
    );
}
