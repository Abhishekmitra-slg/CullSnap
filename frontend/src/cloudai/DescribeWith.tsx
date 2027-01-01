import {useEffect, useState, type ReactNode} from 'react';
import {GetVLMDetailedStatus, UseAIProvider, WithdrawAIConsent} from '../../wailsjs/go/app/App';
import type {AIProviderInfo, VLMDetailedStatus} from '../backend';
import {ON_THIS_COMPUTER, OWN_MODEL} from '../aiWords';
import {reportError} from '../errorLog';
import type {Labels} from '../settings/fields';
import {messageOf} from '../settings/useSettings';
import {Button} from '../ui/Button/Button';
import {monthUse} from './format';
import {ProviderSheet} from './ProviderSheet';
import type {Providers} from './providers';
import settings from '../settings/settings.module.css';
import {useConsent} from './useConsent';
import styles from './cloudai.module.css';

const LOCAL = 'local';

/** What a provider still lacks before it can describe photos, and the step that adds it. */
function missing(p: AIProviderInfo): {text: string; step: string; consent?: boolean} | null {
    if (p.keyState === 'missing') return {text: 'Key missing', step: 'Enter key'};
    if (!p.model) return {text: 'No model chosen', step: 'Choose model'};
    if (!p.tested) return {text: 'Not tested yet', step: 'Test'};
    if (!p.consented) return {text: 'Needs your agreement', step: 'Review', consent: true};
    return null;
}

/** A line of figures, with only the amounts in figures of one width. */
const Amounts = ({text}: {text: string}) => text.split(/(\$?\d[\d.,]*[kM]?)/)
    .map((part, i) => (i % 2 ? <span key={i} className={styles.amount}>{part}</span> : part));

interface DescribeWithProps {
    providers: Providers;
    labels: Labels;
    /** The open photo, shown as the sample before the agreement. '' for none. */
    photoPath: string;
    /** Whether AI scoring is on. Without it nothing is described, by anyone. */
    scoring: boolean;
    /** The window that sets up the model of this computer. */
    setupOpen: boolean;
    onSetUp: () => void;
}

/** Who describes photos: CullSnap's model, or a provider with the person's own key. */
export function DescribeWith({providers: {data, problem, reload}, labels, photoPath, scoring, setupOpen, onSetUp}: DescribeWithProps) {
    const [engine, setEngine] = useState<VLMDetailedStatus | null>(null);
    // The id of the provider whose sheet is open, '' to add one.
    const [editing, setEditing] = useState<string | null>(null);
    const [failed, setFailed] = useState<string | null>(null);
    const consent = useConsent(photoPath, reload, setFailed);

    // Runs again when the model setup window closes, so its result shows here.
    useEffect(() => {
        if (!setupOpen) GetVLMDetailedStatus().then(setEngine).catch(e => reportError('cloudai: engine status', e));
    }, [setupOpen]);

    const run = async (change: () => Promise<unknown>) => {
        setFailed(null);
        try {
            await change();
        } catch (e) {
            reportError('cloudai: settings', e);
            setFailed(messageOf(e));
        }
        await reload();
    };

    const failure = (failed ?? problem) && <div role="alert" className={styles.failed}>{failed ?? problem}</div>;
    const withdraw = (p: AIProviderInfo) => (
        <Button size="small" kind="quiet" aria-label={`Withdraw agreement for ${p.name}`} onClick={() => void run(() => WithdrawAIConsent(p.id))}>
            Withdraw agreement
        </Button>
    );

    if (!scoring) {
        return (
            <div className={styles.block}>
                <p className={settings.help}>Turn on AI analysis to use this.</p>
                {data?.providers.filter(p => p.consented).map(p => (
                    <div key={p.id} className={styles.row}>
                        <span>{p.name} still has your agreement to receive photos.</span>
                        {withdraw(p)}
                    </div>
                ))}
                {failure}
            </div>
        );
    }

    const radio = (id: string, checked: boolean, disabled: boolean, name: string, model: string, second: ReactNode) => (
        <label className={styles.choice}>
            <input type="radio" name="describe-with" checked={checked} disabled={disabled}
                onChange={() => void run(() => UseAIProvider(id))} />
            <span className={styles.line}><strong>{name}</strong>{model && ` · ${model}`}</span>
            <span className={`${styles.line} ${styles.facts}`}>{second}</span>
        </label>
    );

    return (
        <div className={styles.block}>
            {data && (
                <div role="radiogroup" {...labels} className={styles.choices}>
                    <div className={styles.provider}>
                        {radio(LOCAL, data.active === LOCAL, false, OWN_MODEL, engine?.modelName ?? '',
                            [ON_THIS_COMPUTER, !engine ? '' : !engine.modelName ? 'not downloaded' : engine.state === 'ready' ? 'loaded' : 'downloaded']
                                .filter(Boolean).join(' · '))}
                        {engine && !engine.modelName && (
                            <div className={styles.actions}>
                                <Button size="small" kind="quiet" onClick={onSetUp}>Download a description model</Button>
                            </div>
                        )}
                    </div>
                    {data.providers.map(p => {
                        const lack = missing(p);
                        const key = p.keyState === 'missing' ? 'no key' : p.keyState === 'none' ? 'no key needed'
                            : `key ends in ${p.keyHint}${p.keyState === 'session' ? ', until CullSnap closes' : ''}`;
                        return (
                            <div key={p.id} className={styles.provider}>
                                {radio(p.id, p.active, !!lack && !p.active, p.name, p.model || 'no model chosen',
                                    <>{key} · <Amounts text={monthUse(p)} /></>)}
                                <div className={styles.actions}>
                                    {lack && <span className={styles.warning}>{lack.text}</span>}
                                    {lack && (
                                        <Button size="small" kind="quiet" aria-label={`${lack.step}: ${p.name}`}
                                            onClick={() => { setFailed(null); if (lack.consent) void consent.ask(p.id); else setEditing(p.id); }}>
                                            {lack.step}
                                        </Button>
                                    )}
                                    <Button size="small" kind="quiet" aria-label={`Edit ${p.name}`} onClick={() => setEditing(p.id)}>Edit</Button>
                                    {p.consented && withdraw(p)}
                                </div>
                            </div>
                        );
                    })}
                </div>
            )}
            {data && <div><Button size="small" onClick={() => setEditing('')}>Add a provider…</Button></div>}
            {failure}
            {data && editing !== null && (
                <ProviderSheet
                    profiles={data.profiles}
                    providers={data.providers}
                    providerID={editing}
                    reload={reload}
                    onConsent={id => { setEditing(null); void consent.ask(id); }}
                    onClose={() => { setEditing(null); void reload(); }}
                />
            )}
            {consent.sheet}
        </div>
    );
}
