import {useCallback, useEffect, useRef, useState} from 'react';
import {
    AgreeToOwnAssistant, GetOwnAssistant, GetOwnAssistantConsent, ListAIModels, SetOwnAssistantLimit,
    TestOwnAssistant, WithdrawOwnAssistantConsent,
} from '../../../wailsjs/go/app/App';
import {OWN_ASSISTANT_NAME, ownAssistantSendsTo} from '../../aiWords';
import type {AIConsentRequest, AIModel, OwnAssistant as Setup} from '../../backend';
import {ConsentSheet} from '../../cloudai/ConsentSheet';
import {reportError} from '../../errorLog';
import {messageOf} from '../../settings/useSettings';
import {Button} from '../../ui/Button/Button';
import {Select} from '../../ui/Select/Select';
import settings from '../../settings/settings.module.css';
import {NOT_SENT, SEES, WRITTEN} from './words';
import styles from './setup.module.css';

// The menu of a provider's models: those that it suggests first, and none that
// can't take a picture.
function menu(models: readonly AIModel[], own: string) {
    const usable = models.filter(one => one.pictures !== 'no' && one.id !== own);
    usable.sort((a, b) => Number(!a.why) - Number(!b.why));
    return [
        {value: '', label: own},
        ...usable.map(one => ({value: one.id, label: one.why ? `${one.id} (${one.why})` : one.id})),
    ];
}

const line = (key: string) => key === 'conversation' ? WRITTEN : SEES[key] ?? key;

/** CullSnap's own assistant, which runs on an AI provider the person added. */
export function OwnAssistant({photoPath}: {photoPath: string}) {
    // null while it is read, and for good where it is not offered yet.
    const [setup, setSetup] = useState<Setup | null>(null);
    const [provider, setProvider] = useState('');
    const [model, setModel] = useState('');
    // The provider's list, null until it was asked for. It is not asked for
    // unasked, as that sends the key to the provider.
    const [models, setModels] = useState<AIModel[] | null>(null);
    // The provider of the list that is wanted, as another may be chosen while
    // one is on the way.
    const wanted = useRef('');
    const [limit, setLimit] = useState('');
    const [consent, setConsent] = useState<AIConsentRequest | null>(null);
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState('');

    const reload = useCallback(async () => {
        try {
            const next = await GetOwnAssistant();
            setSetup(next);
            setProvider(next.providerID || next.providers.find(one => one.tested)?.id || '');
            setModel(next.model);
            setLimit(next.limitUSD.toFixed(2));
        } catch {
            setSetup(null);
        }
    }, []);
    useEffect(() => {
        void reload();
    }, [reload]);

    const attempt = async (what: string, run: () => Promise<void>) => {
        setProblem('');
        setBusy(true);
        try {
            await run();
        } catch (e) {
            reportError(`own assistant: ${what}`, e);
            setProblem(messageOf(e));
        }
        setBusy(false);
    };

    if (!setup) return null;
    // Not a number is not in the range either.
    const wrongLimit = !(Number(limit) >= 0.01 && Number(limit) <= 100);
    const usable = setup.providers.filter(one => one.tested);
    const chosen = usable.find(one => one.id === provider);
    // What is on screen is what was checked.
    const checked = setup.tested && provider === setup.providerID && (model.trim() || chosen?.model) === setup.model;

    return (
        <>
        <div role="group" aria-label={OWN_ASSISTANT_NAME} className={`${settings.block} ${styles.row}`}>
            <div className={settings.item}>
                <span><strong>{OWN_ASSISTANT_NAME}</strong> · {checked && setup.agreed ? 'Ready' : 'Not set up'}</span>
            </div>
            <p className={settings.muted}>Runs on an AI provider you added. Same key, same budget.</p>
            {usable.length === 0 ? (
                <p className={settings.muted}>Add an AI provider and test it first. Adding one needs AI analysis switched on.</p>
            ) : <>
                <Select label="Provider" value={provider} options={usable.map(one => ({value: one.id, label: one.name}))}
                    onChange={id => {
                        wanted.current = '';
                        setProvider(id);
                        setModel('');
                        setModels(null);
                    }} />
                {models?.length && chosen ? (
                    <Select label="Model" value={model === chosen.model ? '' : model}
                        options={menu(models, chosen.model)} onChange={setModel} />
                ) : (
                    // The list belongs to the field, not to the buttons of the row.
                    <div className={styles.model}>
                        <label className={styles.field}>
                            Model
                            <input value={model} placeholder={chosen?.model} spellCheck={false} onChange={e => setModel(e.target.value)} />
                        </label>
                        <Button size="small" kind="quiet" busy={busy} disabled={!chosen} onClick={() => void attempt('models', async () => {
                            wanted.current = provider;
                            const found = await ListAIModels(provider) ?? [];
                            if (wanted.current !== provider) return;
                            if (!found.length) setProblem('This provider has no list of models. Type the name.');
                            setModels(found);
                        })}>Choose from a list</Button>
                    </div>
                )}
                <div className={settings.buttons}>
                    {!checked && <Button size="small" busy={busy} disabled={!chosen} onClick={() => void attempt('check', async () => {
                        const result = await TestOwnAssistant(provider, model.trim());
                        if (!result.works) setProblem(result.problem);
                        else await reload();
                    })}>Check this model</Button>}
                    {checked && !setup.agreed && <Button size="small" onClick={() => void attempt('consent', async () =>
                        setConsent(await GetOwnAssistantConsent(photoPath)))}>Set up</Button>}
                    {setup.agreed && <Button size="small" kind="quiet" onClick={() => void attempt('withdraw', async () => {
                        await WithdrawOwnAssistantConsent();
                        await reload();
                    })}>Withdraw agreement</Button>}
                </div>
                {!checked && <p className={settings.muted}>Sends a drawing, no photo. It costs a little and counts in the month’s budget.</p>}
                {checked && <>
                    <div className={settings.muted}>{ownAssistantSendsTo(chosen?.name ?? setup.sendsTo)}</div>
                    <label className={styles.field}>
                        Limit for one conversation
                        <span>$ <input inputMode="decimal" value={limit} aria-invalid={wrongLimit}
                            onChange={e => setLimit(e.target.value)}
                            onBlur={() => void attempt('limit', async () => {
                                if (wrongLimit || Number(limit) === setup.limitUSD) return;
                                await SetOwnAssistantLimit(Number(limit));
                                await reload();
                            })} /></span>
                    </label>
                    {wrongLimit && <div role="alert" className={settings.failed}>Enter an amount from $0.01 to $100.</div>}
                    {!setup.priced && <p className={settings.muted}>The price of this model is not known, so CullSnap counts tokens instead.</p>}
                </>}
            </>}
            {problem && <div role="alert" className={settings.failed}>{problem}</div>}

            {consent && (
                <ConsentSheet recipient={consent.name} destination={consent.host} purpose={`To answer you as ${OWN_ASSISTANT_NAME}`}
                    sent={consent.sent.map(line)} notSent={[NOT_SENT.replace(/\.$/, '')]} sample={consent.sample ?? null} notes={[]}
                    termsPage={consent.privacyPage} agreeLabel={`Agree to send photos to ${consent.name}`} onCancel={() => setConsent(null)}
                    onAgree={async () => {
                        await AgreeToOwnAssistant(consent.version, consent.host);
                        setConsent(null);
                        await reload();
                    }} />
            )}
        </div>
        <h4 className={styles.others}>Other assistants</h4>
        </>
    );
}
