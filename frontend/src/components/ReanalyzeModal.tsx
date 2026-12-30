import { useState } from 'react';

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
        <div className="export-name-dialog">
            <div
                className="export-name-dialog-box reanalyze-box"
                role="alertdialog"
                aria-modal="true"
                aria-labelledby="reanalyze-title"
                aria-describedby="reanalyze-summary"
                onKeyDown={e => { if (e.key === 'Escape') onClose(); }}
            >
                <h3 id="reanalyze-title">Analyze this folder from scratch?</h3>
                <p id="reanalyze-summary" className="export-failures-summary">
                    The AI scores, descriptions and rankings of {photoCount === 1 ? '1 photo' : `all ${photoCount} photos`} are
                    made again, which can take a while. Your photos, ratings and selections do not change.
                </p>
                <label className="reanalyze-forget">
                    <input type="checkbox" checked={forgetPeople} onChange={e => setForgetPeople(e.target.checked)} />
                    <span>
                        Also forget the people in this folder
                        <small>
                            {forgetPeople
                                ? 'Names, merges and hidden people will be lost. This cannot be undone.'
                                : 'Names, merges and hidden people are kept.'}
                        </small>
                    </span>
                </label>
                <div className="export-name-dialog-actions">
                    <button className="btn outline" onClick={onClose} autoFocus>Cancel</button>
                    <button className="btn btn-gradient" onClick={() => onConfirm(forgetPeople)}>Analyze again</button>
                </div>
            </div>
        </div>
    );
}
