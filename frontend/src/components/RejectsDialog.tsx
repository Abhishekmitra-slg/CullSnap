import type {RejectPlan} from '../backend';
import { baseName } from '../paths';
import { AlertDialog } from '../ui/AlertDialog/AlertDialog';

/** How many names are listed. A folder can have thousands of rejects. */
const LISTED = 100;

interface RejectsDialogProps {
    plan: RejectPlan;
    partners: boolean;
    loading: boolean;
    onPartners: (partners: boolean) => void;
    onConfirm: () => void;
    onClose: () => void;
    /** The assistant whose request opened this. */
    askedBy?: string;
}

/** Says what a move of the rejects would take, before it does. */
export function RejectsDialog({ plan, partners, loading, onPartners, onConfirm, onClose, askedBy }: RejectsDialogProps) {
    const photos = plan.shots.length;
    const size = plan.bytes < 1e9 ? `${(plan.bytes / 1e6).toFixed(1)} MB` : `${(plan.bytes / 1e9).toFixed(1)} GB`;
    return (
        <AlertDialog
            askedBy={askedBy}
            title={`Move ${photos.toLocaleString('en-US')} ${photos === 1 ? 'reject' : 'rejects'}?`}
            description={`${plan.files.toLocaleString('en-US')} ${plan.files === 1 ? 'file' : 'files'}, ${size}, go to a folder named “CullSnap Rejects” beside them. Nothing is deleted, and you can put them back.`}
            confirmLabel="Move rejects"
            confirmDisabled={loading}
            onConfirm={onConfirm}
            onClose={onClose}
        >
            {(partners || plan.partnersStay > 0) && (
                <label>
                    <input type="checkbox" checked={partners} onChange={e => onPartners(e.target.checked)} />
                    {' '}Also move the RAW or JPEG partner of a rejected photo
                </label>
            )}
            {plan.notFound.length > 0 && <p>{plan.notFound.length === 1
                ? '1 rejected photo is not on the disk.'
                : `${plan.notFound.length.toLocaleString('en-US')} rejected photos are not on the disk.`}</p>}
            {/* eslint-disable-next-line jsx-a11y-x/no-noninteractive-tabindex -- a list that scrolls must be reachable by keyboard */}
            <ul className="rejects-list" tabIndex={0} aria-label="Files to move">
                {plan.shots.slice(0, LISTED).map(shot => <li key={shot.photo}>{shot.files.map(baseName).join(', ')}</li>)}
                {photos > LISTED && <li>and {(photos - LISTED).toLocaleString('en-US')} more</li>}
            </ul>
        </AlertDialog>
    );
}
