import {useEffect, useRef, useState} from 'react';
import {CheckInstructions, GetVLMCustomInstructions, SetVLMCustomInstructions} from '../../wailsjs/go/app/App';
import type {app} from '../../wailsjs/go/models';
import {aboutDollars} from '../cloudai/format';
import {PromptDialog} from '../cloudai/PromptDialog';
import {reportError} from '../errorLog';
import {Button} from '../ui/Button/Button';
import styles from './settings.module.css';

/** The most characters of instructions, as the backend keeps them. */
const MAX_CHARACTERS = 2_000;
/** How long the typing rests before the figures under the box are counted. */
const COUNT_AFTER_MS = 300;

interface InstructionsProps {
    report: (id: string, change: () => Promise<unknown>) => Promise<boolean>;
    labels: {'aria-labelledby': string; 'aria-describedby': string | undefined};
}

const number = (n: number) => n.toLocaleString('en-US');

function figures(length: number, check: app.InstructionCheck | null): string {
    let text = `${number(length)} / ${number(MAX_CHARACTERS)}`;
    if (!check || check.tokensPerPhoto === 0) return text;
    text += ` · adds about ${number(check.tokensPerPhoto)} tokens per photo`;
    if (check.priced) {
        const usd = aboutDollars(check.usdPerThousandPhotos);
        text += `, ${usd.startsWith('$') ? `about ${usd}` : usd} per 1,000 photos`;
    }
    return text;
}

function leftOut(lines: string[]): string {
    const what = lines.length === 1 ? 'one line because it looks' : `${lines.length} lines because they look`;
    return `CullSnap left out ${what} like CullSnap’s own answer format: “${lines[0]}”`;
}

/** The person's own text, which is added to CullSnap's prompts. */
export function Instructions({report, labels}: InstructionsProps) {
    const [text, setText] = useState('');
    const [check, setCheck] = useState<app.InstructionCheck | null>(null);
    const [dropped, setDropped] = useState<string[]>([]);
    const [shown, setShown] = useState(false);
    const saved = useRef('');
    const latest = useRef('');
    const saving = useRef<Promise<unknown>>(Promise.resolve());
    const change = (next: string) => {
        latest.current = next;
        setText(next);
    };

    useEffect(() => {
        GetVLMCustomInstructions().then(found => {
            saved.current = found ?? '';
            change(found ?? '');
        }).catch(e => reportError('settings: instructions', e));
    }, []);

    useEffect(() => {
        let stale = false;
        const timer = setTimeout(() => {
            Promise.resolve(CheckInstructions(text))
                .then(found => { if (!stale) setCheck(found ?? null); })
                .catch(e => reportError('settings: counting instructions', e));
        }, COUNT_AFTER_MS);
        return () => {
            stale = true;
            clearTimeout(timer);
        };
    }, [text]);

    const save = () => {
        const value = latest.current;
        if (value === saved.current) return;
        saving.current = report('aiInstructions', async () => {
            // The answer is the text without what was refused; which lines
            // those were is asked beside it, and only for the note.
            const [kept, checked] = await Promise.all([
                SetVLMCustomInstructions(value),
                Promise.resolve(CheckInstructions(value)).catch(() => null),
            ]);
            saved.current = kept;
            setDropped(checked?.dropped ?? []);
            change(kept);
        });
    };
    // Closing the view while the box has the focus sends no blur.
    const saveNow = useRef(save);
    useEffect(() => { saveNow.current = save; });
    useEffect(() => () => saveNow.current(), []);

    return (
        <div className={styles.block}>
            <textarea {...labels} className={styles.instructions} maxLength={MAX_CHARACTERS} value={text}
                placeholder="e.g. Prefer photos with natural lighting. Penalise motion blur."
                onChange={e => { change(e.target.value); setDropped([]); }} onBlur={save} />
            <div className={styles.muted}>{figures(text.length, check)}</div>
            {!!check?.localCharacters && (
                <div className={styles.muted}>The model on this computer reads only the first {number(check.localCharacters)} characters.</div>
            )}
            {dropped.length > 0 && <div role="status" className={styles.muted}>{leftOut(dropped)}</div>}
            <div className={styles.muted}>Photos already described keep their description. Analyze again to use the new text.</div>
            <div className={styles.buttons}>
                {/* After the save, so that the dialog shows what was just typed. */}
                <Button size="small" onClick={() => void saving.current.then(() => setShown(true))}>Show the full prompt</Button>
            </div>
            {shown && <PromptDialog onClose={() => setShown(false)} />}
        </div>
    );
}
