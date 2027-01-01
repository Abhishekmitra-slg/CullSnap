import {useEffect, useState} from 'react';
import {GetPromptPreview} from '../../wailsjs/go/app/App';
import type {app} from '../../wailsjs/go/models';
import {ClipboardSetText} from '../../wailsjs/runtime/runtime';
import {reportError} from '../errorLog';
import {messageOf} from '../settings/useSettings';
import {Button} from '../ui/Button/Button';
import {Dialog} from '../ui/Dialog/Dialog';
import {Tabs} from '../ui/Tabs/Tabs';
import styles from './cloudai.module.css';

const STEPS = [
    {value: 'describe', label: 'Describe', message: 'Sent with each photo'},
    {value: 'compare', label: 'Compare', message: 'Sent with the photos that are compared'},
];

type Prompts = Record<string, app.PromptPreview>;

function parts(prompt: app.PromptPreview, message: string) {
    return [
        {title: 'CullSnap’s instructions', text: prompt.system},
        {title: 'Your instructions', text: prompt.yours || 'None'},
        {title: message, text: prompt.message},
    ];
}

/** The text that goes with the photos, whole. It can be read and copied, not changed. */
export function PromptDialog({onClose}: {onClose: () => void}) {
    const [step, setStep] = useState('describe');
    const [prompts, setPrompts] = useState<Prompts | null>(null);
    const [problem, setProblem] = useState<string | null>(null);
    const [copied, setCopied] = useState(false);
    useEffect(() => {
        Promise.all(STEPS.map(s => GetPromptPreview(s.value)))
            .then(found => setPrompts(Object.fromEntries(STEPS.map((s, i) => [s.value, found[i]]))))
            .catch(e => {
                reportError('cloudai: prompt preview', e);
                setProblem(messageOf(e));
            });
    }, []);

    const copy = async () => {
        const shown = STEPS.find(s => s.value === step);
        if (!prompts || !shown) return;
        const text = parts(prompts[step], shown.message).map(p => `${p.title}\n\n${p.text}`).join('\n\n');
        try {
            if (!await ClipboardSetText(text)) throw new Error('the clipboard did not take it');
            setCopied(true);
        } catch (e) {
            reportError('cloudai: copy the prompt', e);
            setProblem('The text could not be copied.');
        }
    };

    return (
        <Dialog title="The full prompt" size="large" onClose={onClose} footer={<>
            <Button onClick={() => void copy()}>{copied ? 'Copied' : 'Copy'}</Button>
            <Button onClick={onClose}>Close</Button>
        </>}>
            {problem && <div role="alert" className={styles.failed}>{problem}</div>}
            {prompts && (<div className={styles.promptSteps}>
                <Tabs label="Step" value={step} onChange={next => { setStep(next); setCopied(false); }}
                    tabs={STEPS.map(s => ({value: s.value, label: s.label, content: (
                        <div className={styles.prompt}>
                            {parts(prompts[s.value], s.message).map(part => (
                                <section key={part.title}>
                                    <h3>{part.title}</h3>
                                    <pre>{part.text}</pre>
                                </section>
                            ))}
                        </div>
                    )}))} />
            </div>)}
        </Dialog>
    );
}
