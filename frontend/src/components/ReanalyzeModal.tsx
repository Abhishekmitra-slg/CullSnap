import { useState } from 'react';
import { AlertDialog } from '../ui/AlertDialog/AlertDialog';
import styles from './ReanalyzeModal.module.css';

interface ReanalyzeModalProps {
    photoCount: number;
    onConfirm: (forgetPeople: boolean) => void;
    onClose: () => void;
}

/**
 * Says what analyzing from scratch replaces before it does so. Forgetting the people
 * is offered because it is the only way to undo a merge.
 */
export function ReanalyzeModal({ photoCount, onConfirm, onClose }: ReanalyzeModalProps) {
    const [forgetPeople, setForgetPeople] = useState(false);
    return (
        <AlertDialog
            title="Analyze this folder from scratch?"
            description={
                <span className={styles.summary}>
                    The AI scores, descriptions and rankings of {photoCount === 1 ? '1 photo' : `all ${photoCount} photos`} are
                    made again, which can take a while. Your photos, ratings and selections do not change.
                </span>
            }
            // Only the forgotten people can't be brought back.
            danger={forgetPeople}
            confirmLabel="Analyze again"
            onConfirm={() => onConfirm(forgetPeople)}
            onClose={onClose}
        >
            <label className={styles.forget}>
                <input type="checkbox" checked={forgetPeople} onChange={e => setForgetPeople(e.target.checked)} />
                <span>
                    Also forget the people in this folder
                    <small className={styles.hint}>
                        {forgetPeople
                            ? 'Names, merges and hidden people will be lost. This cannot be undone.'
                            : 'Names, merges and hidden people are kept.'}
                    </small>
                </span>
            </label>
        </AlertDialog>
    );
}
