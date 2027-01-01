import {useEffect, useRef, useState} from 'react';
import {CircleAlert, CircleCheck} from 'lucide-react';
import {
    CancelAITest, ListAIModels, RemoveAIProvider, SaveAIProvider, SaveAIProviderKey, TestAIProvider,
} from '../../wailsjs/go/app/App';
import {AIProviderInput, type AIModel, type AIProfileInfo, type AIProviderInfo, type AITestResult} from '../backend';
import {reportError} from '../errorLog';
import {messageOf} from '../settings/useSettings';
import {AlertDialog} from '../ui/AlertDialog/AlertDialog';
import {Button} from '../ui/Button/Button';
import {ComboSelect, type ComboSelectGroup, type ComboSelectOption} from '../ui/ComboSelect/ComboSelect';
import {Dialog} from '../ui/Dialog/Dialog';
import {Select} from '../ui/Select/Select';
import {ExternalLink} from './ExternalLink';
import {costPerPhoto, forgetEstimate, knownCostPerPhoto, photosFor, testCost} from './estimate';
import {day, money, tokens} from './format';
import styles from './cloudai.module.css';

/** What the backend says on a computer without a keychain (errNoKeychain). */
export const NO_KEYCHAIN = 'This computer has no keychain that CullSnap can use';

const QUOTE_LENGTH = 300;
const MIN_BUDGET = 0.5;
const BUDGETS = [1, 5, 10, 25];
const TOKEN_LIMITS = [500_000, 1_000_000, 2_000_000, 5_000_000, 10_000_000];

type Part = 'provider' | 'key' | 'model' | 'price' | 'budget' | 'test';

const PART_NAMES: Record<Part, string> = {
    provider: 'Provider', key: 'API key', model: 'Model', price: 'Model', budget: 'Budget', test: 'Connection test',
};

/** The part that a thrown error belongs to, by the backend's words for it (ai_providers.go). */
function partOf(message: string): Part | null {
    if (/refused the key|API key|keychain|no credit/.test(message)) return 'key';
    if (/offer this model|see pictures|can't be read|Choose a model/.test(message)) return 'model';
    if (/budget is used up/.test(message)) return 'budget';
    if (/sends requests elsewhere/.test(message)) return 'provider';
    return null;
}

/** Why something failed: by its sign and its colour. */
function Failure({text, quote}: {text: string; quote?: string}) {
    return (
        <div role="alert" className={`${styles.outcome} ${styles.failed}`}>
            <CircleAlert size={14} strokeWidth={1.5} aria-hidden="true" />
            <div>
                {text}
                {quote && <blockquote className={styles.quote}>{quote.slice(0, QUOTE_LENGTH)}</blockquote>}
            </div>
        </div>
    );
}

const WHY: Record<string, string> = {cheapest: 'lowest cost', stronger: 'stronger'};

/** The models as the menu lists them: those suggested first, those that can't see pictures last. */
function groups(models: AIModel[], local: boolean, of: (m: AIModel) => number | null): ComboSelectGroup[] {
    const option = (m: AIModel): ComboSelectOption => {
        const cost = of(m);
        return {
            value: m.id,
            label: m.name || m.id,
            note: WHY[m.why],
            detail: local ? undefined : cost === null ? 'price unknown' : `about ${money(cost * 1000)} per 1,000 photos`,
        };
    };
    const sees = models.filter(m => m.pictures !== 'no');
    const suggested = sees.filter(m => m.why).sort((a, b) => Number(b.why === 'cheapest') - Number(a.why === 'cheapest'));
    return [
        {label: 'Recommended', options: suggested.map(option)},
        {label: 'All models', options: sees.filter(m => !m.why).map(option)},
        {label: 'Can’t see pictures', options: models.filter(m => m.pictures === 'no').map(option), disabled: true, collapsed: true},
    ];
}

const needsSwitch = (address: string) =>
    /^\s*http:\/\//i.test(address) && !/^\s*http:\/\/(localhost|127(\.\d+){3}|\[::1\])([:/]|\s*$)/i.test(address);

interface ProviderSheetProps {
    profiles: AIProfileInfo[];
    providers: AIProviderInfo[];
    /** The provider to change, '' to add one. */
    providerID: string;
    reload: () => Promise<void>;
    /** The person goes on to the agreement. */
    onConsent: (id: string) => void;
    onClose: () => void;
}

/** Sets up one provider: kind, key, model, budget and a test, in this order. */
export function ProviderSheet({profiles, providers, providerID, reload, onConsent, onClose}: ProviderSheetProps) {
    const [id, setID] = useState(providerID);
    const provider = providers.find(p => p.id === id);
    const [kind, setKind] = useState(provider?.profile ?? profiles[0]?.id ?? '');
    const profile = profiles.find(p => p.id === (provider?.profile ?? kind));
    const [name, setName] = useState(provider?.name ?? '');
    // null until typed: a profile such as Ollama brings an address of its own.
    const [typedAddress, setAddress] = useState<string | null>(provider?.baseURL ?? null);
    const address = typedAddress ?? profile?.baseURL ?? '';
    const [plainHTTP, setPlainHTTP] = useState(provider?.plainHTTP ?? false);
    const [auth, setAuth] = useState<'bearer' | 'api-key'>(provider?.auth === 'api-key' ? 'api-key' : 'bearer');

    // The key is only ever in the field itself, never in the state of the page.
    const keyField = useRef<HTMLInputElement>(null);
    const [replacing, setReplacing] = useState(false);
    // Only whether something is in the field, for the button beside it.
    const [keyTyped, setKeyTyped] = useState(false);
    const [noKeychain, setNoKeychain] = useState(false);

    const [models, setModels] = useState<AIModel[] | null>(null);
    const [typing, setTyping] = useState<string | null>(null);
    const [prices, setPrices] = useState<{in: string; out: string} | null>(null);
    const [otherBudget, setOtherBudget] = useState<string | null>(null);

    const [busy, setBusy] = useState<Part | null>(null);
    const [problem, setProblem] = useState<{part: Part; text: string} | null>(null);
    const [result, setResult] = useState<AITestResult | null>(null);
    const [removing, setRemoving] = useState(false);
    // A provider that this sheet added and that got no key is taken back on closing.
    const added = useRef(false);
    const testing = useRef(false);
    useEffect(() => () => {
        if (testing.current) CancelAITest().catch(e => reportError('cloudai: cancel test', e));
    }, []);

    // Its address can be changed. Only a server of the person's own also has a
    // name and a way to send the key to choose.
    const custom = profile !== undefined && !profile.baseURLFixed;
    const own = profile?.id === 'custom';
    const hasKey = provider?.keyState === 'set' || provider?.keyState === 'session';
    const keyDone = !!provider && provider.keyState !== 'missing' && (hasKey || !profile?.needsKey);
    // A program on this computer or in the network: nothing here costs money. Before
    // it is added, only the programs that the list names are known to be one.
    const free = provider ? provider.local
        : kind === 'custom' ? /^\s*(http:\/\/|https:\/\/(localhost|127(\.\d+){3}|\[::1\])([:/]|\s*$))/i.test(address ?? '')
            : !!profile && !profile.needsKey;

    /** Runs one change of a part, and says there why it failed. */
    const run = async (part: Part, change: () => Promise<unknown>) => {
        setBusy(part);
        setProblem(null);
        try {
            await change();
            return true;
        } catch (e) {
            reportError(`cloudai: ${part}`, e);
            const text = messageOf(e);
            setProblem({part: partOf(text) ?? part, text});
            return false;
        } finally {
            setBusy(null);
        }
    };

    /** Saves the saved provider with a change. A typed price goes back with it, for the same model. */
    const change = (part: Part, changes: Partial<AIProviderInput>) => run(part, async () => {
        if (!provider) return;
        const keeps = provider.priceSource === 'typed' && (changes.model ?? provider.model) === provider.model;
        await SaveAIProvider(AIProviderInput.createFrom({
            id: provider.id, profile: provider.profile, name: provider.name, baseURL: provider.baseURL,
            plainHTTP: provider.plainHTTP, auth: provider.auth, model: provider.model,
            priceIn: keeps ? provider.priceIn : '', priceOut: keeps ? provider.priceOut : '',
            ...changes,
        }));
        // A figure made at another price no longer holds.
        if (part === 'price') forgetEstimate(provider.id);
        setResult(null);
        await reload();
    });

    /** Adds the provider if it is not there yet, and returns its id. */
    const ensure = async () => {
        if (id) return id;
        const made = await SaveAIProvider(AIProviderInput.createFrom({
            id: '', profile: kind, name: own ? name : '', baseURL: custom ? address : '',
            plainHTTP: custom && needsSwitch(address) && plainHTTP, auth: own ? auth : '', model: '',
            priceIn: '', priceOut: '',
        }));
        added.current = true;
        setID(made);
        await reload();
        return made;
    };

    const saveKey = async (untilQuit: boolean) => {
        // A key goes to the saved address, so changes to it are saved first.
        if (busy === 'key' || addressChanged) return;
        if (!keyField.current?.value) {
            setProblem({part: 'key', text: 'Enter the key first'});
            return;
        }
        setBusy('key');
        setProblem(null);
        let target: string;
        try {
            target = await ensure();
        } catch (e) {
            reportError('cloudai: provider', e);
            setProblem({part: 'provider', text: messageOf(e)});
            setBusy(null);
            return;
        }
        const field = keyField.current;
        let saved = false;
        try {
            await SaveAIProviderKey(target, field?.value ?? '', untilQuit);
            added.current = false;
            setReplacing(false);
            setNoKeychain(false);
            setResult(null);
            saved = true;
        } catch (e) {
            // Not reported: an error of this call is kept away from every log of the window.
            if (messageOf(e) === NO_KEYCHAIN) setNoKeychain(true);
            else setProblem({part: 'key', text: messageOf(e)});
        }
        if (field) field.value = '';
        setKeyTyped(false);
        await reload();
        // Another key can list other models.
        if (saved) setModels(null);
        setBusy(null);
    };

    const loadModels = async () => {
        if (!provider) return;
        let found: AIModel[] = [];
        if (!await run('model', async () => { found = await ListAIModels(provider.id) ?? []; })) {
            setModels([]);
            return;
        }
        setModels(found);
        // The lowest-cost suggestion is chosen at first.
        const first = found.find(m => m.why === 'cheapest' && m.pictures !== 'no');
        if (!provider.model && first) await change('model', {model: first.id});
    };
    const listFor = keyDone && models === null ? `${provider.id} ${provider.keyHint} ${provider.baseURL}` : '';
    const asked = useRef('');
    useEffect(() => {
        if (!listFor) {
            asked.current = '';
        } else if (asked.current !== listFor) {
            asked.current = listFor;
            void loadModels();
        }
    });

    const saveAddress = () => change('provider', {
        name: own ? name : '', baseURL: address, plainHTTP: needsSwitch(address) && plainHTTP, auth: own ? auth : '',
    }).then(saved => { if (saved) setModels(null); });
    const addressChanged = !!provider && custom
        // A profile with a name of its own has no field for the name or the key.
        && (own && (name !== provider.name || auth !== (provider.auth || 'bearer')) || address !== provider.baseURL
            || (needsSwitch(address) && plainHTTP) !== provider.plainHTTP);

    const test = async () => {
        if (!provider) return;
        setResult(null);
        testing.current = true;
        await run('test', async () => {
            setResult(await TestAIProvider(provider.id));
            await reload();
        });
        testing.current = false;
    };

    const close = () => {
        if (added.current && id && profile?.needsKey) {
            RemoveAIProvider(id).catch(e => reportError('cloudai: remove unfinished provider', e)).finally(() => void reload());
        }
        onClose();
    };

    const remove = async () => {
        setRemoving(false);
        if (await run('provider', () => RemoveAIProvider(id))) {
            added.current = false;
            onClose();
        }
    };

    // A failed test is told at the part that has to be changed.
    const failed = result && !result.works ? result : null;
    const failedPart = failed && ((failed.kind || 'test') as Part);
    const failure = (part: Part) => (
        <>
            {problem?.part === part && <Failure text={problem.text} />}
            {failed && failedPart === part && <Failure text={failed.problem} quote={failed.quote} />}
        </>
    );

    const priced = !!provider && provider.priceIn !== '';
    // The backend's figure for the chosen model once it has one, else a general one.
    const perPhoto = provider ? knownCostPerPhoto(provider.id, provider.model) ?? costPerPhoto(provider) : null;

    const priceLine = () => {
        if (!provider?.model) return null;
        if (provider.priceSource === 'local') return <p className={styles.hint}>On this computer or in your network: no cost.</p>;
        if (prices) {
            const field = (label: string, key: 'in' | 'out') => (
                <label className={styles.field}>{label}
                    <input type="text" inputMode="decimal" value={prices[key]}
                        onChange={e => setPrices({...prices, [key]: e.target.value})} />
                </label>
            );
            return (
                <div className={styles.row}>
                    {field('Dollars per million tokens in', 'in')}
                    {field('Dollars per million tokens out', 'out')}
                    <Button size="small" busy={busy === 'price'} onClick={() => void change('price', {priceIn: prices.in.trim(), priceOut: prices.out.trim()})
                        .then(saved => { if (saved) setPrices(null); })}>Save price</Button>
                    <Button size="small" kind="quiet" onClick={() => setPrices(null)}>Cancel</Button>
                    <p className={styles.hint}>Leave both empty to go back to the known price.</p>
                </div>
            );
        }
        const source = provider.priceSource === 'typed' ? 'typed by you'
            : provider.priceSource === 'listed' ? `${profile?.name ?? provider.name}’s list` : 'CullSnap’s list';
        return (
            <div className={styles.row}>
                <span className={styles.hint}>
                    {priced
                        ? `${money(Number(provider.priceIn))} in, ${money(Number(provider.priceOut))} out per million tokens · ${source}${provider.priceDate ? ` of ${day(provider.priceDate)}` : ''}`
                        : 'Price unknown. Enter it, or use a token limit.'}
                </span>
                <Button size="small" kind="quiet"
                    onClick={() => setPrices(provider.priceSource === 'typed' ? {in: provider.priceIn, out: provider.priceOut} : {in: '', out: ''})}>
                    {priced ? 'Change' : 'Enter price'}
                </Button>
            </div>
        );
    };

    const budget = () => {
        if (!provider || provider.priceSource === 'local') return null;
        const limit = priced ? provider.limitUSD : provider.limitTokens;
        const presets = priced ? BUDGETS : TOKEN_LIMITS;
        const chosen = otherBudget !== null ? 'other' : limit === 0 ? 'none' : presets.includes(limit) ? String(limit) : 'other';
        const save = (value: number) => change('budget', priced ? {limitUSD: value} : {limitTokens: value});
        const saveOther = () => {
            const value = Number(otherBudget);
            if (!Number.isFinite(value) || (priced ? value < MIN_BUDGET : value < 1 || !Number.isInteger(value))) {
                setProblem({part: 'budget', text: priced ? `Enter at least ${money(MIN_BUDGET)}` : 'Enter a whole number of tokens'});
                return;
            }
            void save(value).then(saved => { if (saved) setOtherBudget(null); });
        };
        return (
            <>
                <Select
                    label={priced ? 'Budget for a month' : 'Token limit for a month'}
                    value={chosen}
                    options={[
                        ...presets.map(n => ({value: String(n), label: priced ? `$${n}` : `${tokens(n)} tokens`})),
                        {value: 'other', label: priced ? 'Other amount…' : 'Other number…'},
                        {value: 'none', label: 'No monthly budget'},
                    ]}
                    onChange={value => {
                        if (value === 'other') { setOtherBudget(limit ? String(limit) : ''); return; }
                        setOtherBudget(null);
                        void save(value === 'none' ? 0 : Number(value));
                    }}
                />
                {chosen === 'other' && (
                    <div className={styles.row}>
                        {priced && <span aria-hidden="true">$</span>}
                        <input type="text" inputMode="decimal" aria-label={priced ? 'Budget in dollars' : 'Number of tokens'}
                            value={otherBudget ?? String(limit)} onChange={e => setOtherBudget(e.target.value)} />
                        <Button size="small" busy={busy === 'budget'} disabled={otherBudget === null} onClick={saveOther}>Set</Button>
                    </div>
                )}
                {limit === 0 && <p className={styles.hint}>Only the limit of each run applies.</p>}
                {limit > 0 && priced && !!perPhoto && <p className={styles.hint}>{money(limit)} is enough for about {photosFor(limit, perPhoto)} photos.</p>}
                <p className={styles.hint}>CullSnap stops sending at this amount. It is CullSnap’s own count, so also set a limit at the provider.</p>
                {failure('budget')}
            </>
        );
    };

    const keyInput = !hasKey || replacing;

    return (
        <Dialog guide="providers" title={provider ? `Set up ${provider.name}` : 'Add a provider'} onClose={close}
            footer={<>
                {provider && !added.current && <Button kind="quiet" className={styles.apart} onClick={() => setRemoving(true)}>Remove provider…</Button>}
                <Button onClick={close}>Close</Button>
                {provider?.tested && !provider.consented && keyDone && !failed && (
                    <Button kind="primary" onClick={() => onConsent(provider.id)}>Continue to agreement</Button>
                )}
            </>}>
            <div className={styles.sheet}>
                <section className={styles.part} aria-label="Provider">
                    {provider
                        ? <p>Provider: <strong>{profile?.name ?? provider.profile}</strong></p>
                        : <Select label="Provider" value={kind} onChange={next => { setKind(next); setAddress(null); setProblem(null); setNoKeychain(false); }}
                            options={profiles.map(p => ({value: p.id, label: p.name}))} />}
                    {custom && (
                        <>
                            {own && (
                                <label className={styles.field}>Name
                                    <input type="text" value={name} maxLength={100} onChange={e => setName(e.target.value)} />
                                </label>
                            )}
                            <label className={styles.field}>Address
                                <input type="url" value={address} placeholder="https://host/v1" onChange={e => setAddress(e.target.value)} />
                            </label>
                            {needsSwitch(address) && (
                                <label className={styles.choice}>
                                    <input type="checkbox" checked={plainHTTP} onChange={e => setPlainHTTP(e.target.checked)} />
                                    <span>Allow an unencrypted connection to this computer in my network. Others in the network could read the photos and the key.</span>
                                </label>
                            )}
                            {own && (
                                <Select label="How the key is sent" value={auth} onChange={setAuth}
                                    options={[{value: 'bearer', label: 'Authorization: Bearer'}, {value: 'api-key', label: 'api-key header'}]} />
                            )}
                            {addressChanged && (
                                <div className={styles.row}>
                                    <Button size="small" busy={busy === 'provider'} onClick={() => void saveAddress()}>Save changes</Button>
                                    <span className={styles.hint}>A new address deletes the saved key, the test and your agreement.</span>
                                </div>
                            )}
                        </>
                    )}
                    {failure('provider')}
                </section>

                <section className={styles.part} aria-label="Key">
                    {keyInput ? (
                        <>
                            <label className={styles.field}>API key
                                <input ref={keyField} type="password" autoComplete="off" spellCheck={false}
                                    onChange={e => setKeyTyped(e.target.value !== '')}
                                    onKeyDown={e => { if (e.key === 'Enter') void saveKey(noKeychain); }} />
                            </label>
                            <div className={styles.row}>
                                {noKeychain
                                    ? <Button size="small" busy={busy === 'key'} disabled={addressChanged || !keyTyped} onClick={() => void saveKey(true)}>Use until CullSnap closes</Button>
                                    : <Button size="small" busy={busy === 'key'} disabled={addressChanged || !keyTyped} onClick={() => void saveKey(false)}>Save key</Button>}
                                {replacing && <Button size="small" kind="quiet" onClick={() => { setReplacing(false); setNoKeychain(false); setKeyTyped(false); }}>Keep the old key</Button>}
                                {!provider && profile && !profile.needsKey && (
                                    <Button size="small" kind="quiet" onClick={() => void run('provider', async () => { await ensure(); added.current = false; })}>Continue without a key</Button>
                                )}
                                {profile?.keyPage && <ExternalLink href={profile.keyPage}>Get a key</ExternalLink>}
                            </div>
                            {noKeychain && <Failure text={`${NO_KEYCHAIN}. Paste the key again to use it until CullSnap closes.`} />}
                        </>
                    ) : (
                        <div className={styles.row}>
                            <span>
                                {provider?.keyState === 'session' ? 'Key kept until CullSnap closes' : 'Key saved'}, ends in {provider?.keyHint}
                            </span>
                            <Button size="small" onClick={() => setReplacing(true)}>Replace</Button>
                        </div>
                    )}
                    {provider?.keyState === 'missing' && <p className={styles.warning}>The API key is missing. Enter it again.</p>}
                    <p className={styles.hint}>{free
                        ? 'Most programs of your own need no key. One that you save is stored in your system’s keychain, where other programs you run could read it.'
                        : 'Stored in your system’s keychain. Other programs you run could read it there, so use a key made for CullSnap with a spending limit at the provider.'}</p>
                    {failure('key')}
                </section>

                <fieldset className={styles.part} disabled={!keyDone} aria-label="Model">
                    {!keyDone && <p className={styles.hint}>Model: save the key first.</p>}
                    {keyDone && models === null && <p role="status" className={styles.hint}>Asking for the models…</p>}
                    {keyDone && models !== null && (
                        <>
                            <ComboSelect
                                label="Model"
                                groups={groups(models, provider.local, m => knownCostPerPhoto(provider.id, m.id) ?? costPerPhoto(m))}
                                value={provider.model || null}
                                onChange={model => { setTyping(null); void change('model', {model}); }}
                                action={{label: 'Type a name…', onSelect: setTyping}}
                            />
                            {typing !== null && (
                                <div className={styles.row}>
                                    <input type="text" aria-label="Name of the model" value={typing} maxLength={200}
                                        onChange={e => setTyping(e.target.value)} />
                                    <Button size="small" disabled={!typing.trim()} busy={busy === 'model'}
                                        onClick={() => void change('model', {model: typing.trim()}).then(saved => { if (saved) setTyping(null); })}>
                                        Use this name
                                    </Button>
                                </div>
                            )}
                            <p className={styles.hint}>{!free && 'Recommended by price. '}CullSnap has not compared how well models judge photos.</p>
                            {problem && models.length === 0 && <div><Button size="small" onClick={() => setModels(null)}>Ask again</Button></div>}
                        </>
                    )}
                    {failure('model')}
                    {keyDone && priceLine()}
                    {failure('price')}
                </fieldset>

                {keyDone && provider.model && <section className={styles.part} aria-label="Budget">{budget()}</section>}

                <section className={styles.part} aria-label="Connection test">
                    <div className={styles.row}>
                        <Button busy={busy === 'test'} disabled={!keyDone || !provider.model} onClick={() => void test()}>Test connection</Button>
                        <span className={styles.hint}>Sends one drawing, no photo. {free ? 'It costs nothing.' : testCost(provider ?? {priceIn: '', priceOut: ''})}</span>
                    </div>
                    <div role="status">
                        {(result?.works || (!result && provider?.tested && busy !== 'test')) && (
                            <p className={styles.outcome}>
                                <CircleCheck size={14} strokeWidth={1.5} aria-hidden="true" />
                                {result ? `Works. An answer took ${result.seconds.toFixed(1)} s.` : 'Tested: it works.'}
                            </p>
                        )}
                        {failedPart && failedPart !== 'test' && (
                            <p className={styles.outcome}>
                                <CircleAlert size={14} strokeWidth={1.5} aria-hidden="true" />
                                The test failed. See {PART_NAMES[failedPart]} above.
                            </p>
                        )}
                    </div>
                    {failure('test')}
                </section>
            </div>
            {removing && provider && (
                <AlertDialog
                    danger
                    title={`Remove ${provider.name}?`}
                    description={`${provider.keyState === 'session' ? 'Its key is forgotten' : 'Its key is deleted from the keychain'} and your agreement to send it photos is withdrawn. The record of what was spent is kept, and descriptions already made stay.`}
                    confirmLabel="Remove"
                    onConfirm={() => void remove()}
                    onClose={() => setRemoving(false)}
                />
            )}
        </Dialog>
    );
}
