import {useCallback, useEffect, useRef, useState, type ReactNode} from 'react';
import {TriangleAlert} from 'lucide-react';
import {EstimateCloudRun, GetAIScoringStatus, StartCloudRun} from '../../wailsjs/go/app/App';
import {CloudRunOptions, type AIConsentRequest, type CloudRunEstimate} from '../backend';
import {reportError} from '../errorLog';
import {useBackendEvent} from '../hooks/useBackendEvent';
import {formatCount} from '../numbers';
import {messageOf} from '../settings/useSettings';
import {Button} from '../ui/Button/Button';
import {Dialog} from '../ui/Dialog/Dialog';
import {toast} from '../ui/Toast/toast';
import {ProviderConsent} from './ConsentSheet';
import {rememberEstimate} from './estimate';
import {aboutDollars, capDollars, floorCents, money, tokenWords} from './format';
import {closeRunSheet, runLocally, useRunSheetRequest, type RunSheetRequest, type Scope} from './runRequest';
import {loadConsent} from './useConsent';
import styles from './cloudai.module.css';

// What the backend says when the numbers on screen no longer hold (errOldEstimate
// and errChanged). A new estimate is then made.
const OUT_OF_DATE = ['The estimate is out of date. Look at the new one', 'The settings have changed. Look at the new estimate'];

/** Why nothing can be sent that only Settings can mend. */
const IN_SETTINGS = ['noProvider', 'aiOff', 'key', 'test', 'consent'];

const photos = (n: number) => `${formatCount(n)} ${n === 1 ? 'photo' : 'photos'}`;

/** How many photos the limit allows, if not all of them. */
const allowed = (e: CloudRunEstimate) => e.enough > 0 && e.enough < e.photos ? e.enough : null;

/** The limit of the run as it is shown: never above what the month has left. */
const capUSD = (e: CloudRunEstimate) =>
    e.limitUSD > 0 && e.capUSD >= e.monthLeftUSD - 1e-9 ? floorCents(e.monthLeftUSD) : Number(capDollars(e.capUSD).slice(1));

/** What the new numbers say that the old ones did not. */
function changes(before: CloudRunEstimate, now: CloudRunEstimate): string {
    const parts: string[] = [];
    if (now.model !== before.model) parts.push(`the model is ${now.model} (was ${before.model})`);
    if (now.photos !== before.photos) parts.push(`${photos(now.photos)} (was ${formatCount(before.photos)})`);
    if (now.priced && capDollars(now.capUSD) !== capDollars(before.capUSD)) {
        parts.push(`at most ${money(capUSD(now))} (was ${money(capUSD(before))})`);
    }
    if (!now.priced && now.capTokens !== before.capTokens) {
        parts.push(`at most ${tokenWords(now.capTokens)} tokens (was ${tokenWords(before.capTokens)})`);
    }
    return `The estimate was out of date and was made again. ${parts.length ? `Changed: ${parts.join(', ')}.` : 'The numbers are the same.'}`;
}

/** The photos that a selection or a filter leaves, or null with neither. */
export type Narrowed = {paths: string[]; selected: boolean} | null;

interface RunSheetProps {
    request: RunSheetRequest;
    /** The open photo, shown as the sample under "What is sent". '' for none. */
    photoPath: string;
    narrowed?: Narrowed;
    onOpenSettings: (section: 'aiAnalysis' | 'aiProviders') => void;
    onClose: () => void;
}

/** What a run would send and cost, before anything is sent. Cancel has the focus. */
export function RunSheet({request, photoPath, narrowed = null, onOpenSettings, onClose}: RunSheetProps) {
    const {dir, forgetPeople} = request;
    // As they were when the sheet opened: a score that arrives may refilter.
    const [only] = useState(narrowed);
    const [scope, setScope] = useState<Scope>(request.scope);
    const [est, setEst] = useState<CloudRunEstimate | null>(null);
    const [counting, setCounting] = useState(true);
    const [problem, setProblem] = useState<string | null>(null);
    const [news, setNews] = useState('');
    // The limit as typed, null while the estimate's is taken.
    const [cap, setCap] = useState<string | null>(null);
    const [sending, setSending] = useState(false);
    const [localReady, setLocalReady] = useState(false);
    const [sent, setSent] = useState<AIConsentRequest | null>(null);
    const cancel = useRef<HTMLButtonElement>(null);
    // An estimate of an earlier choice must not replace a newer one.
    const asked = useRef(0);

    const count = useCallback(async (of: Scope) => {
        const mine = ++asked.current;
        setCounting(true);
        setCap(null);
        try {
            const found = await EstimateCloudRun(dir, of, only?.paths ?? []);
            if (mine !== asked.current) return null;
            if (found) rememberEstimate(found);
            setEst(found);
            setCounting(false);
            return found;
        } catch (e) {
            if (mine !== asked.current) return null;
            reportError('cloudai: estimate', e);
            setProblem(messageOf(e));
            setEst(null);
            setCounting(false);
            return null;
        }
    }, [dir, only]);
    useEffect(() => { void count(scope); }, [count, scope]);
    useEffect(() => {
        GetAIScoringStatus().then(s => setLocalReady(!!s?.ready && !!s.hasModels))
            .catch(e => reportError('cloudai: local models', e));
    }, []);

    const ready = !counting && !!est?.id;
    const capValue = cap === null ? null : Number(cap.replace(/[\s,$]/g, ''));
    const capProblem = !est || capValue === null ? null
        : !(capValue > 0 && Number.isFinite(capValue)) ? 'Enter an amount above 0'
            : est.priced && est.limitUSD > 0 && capValue > est.monthLeftUSD
                ? `This month’s budget has ${money(floorCents(est.monthLeftUSD))} left`
                : !est.priced && est.limitTokens > 0 && capValue > est.monthLeftTokens
                    ? `This month’s budget has ${formatCount(est.monthLeftTokens)} tokens left` : null;

    const send = async () => {
        if (!est?.id || counting || capProblem) return;
        setSending(true);
        setProblem(null);
        setNews('');
        try {
            await StartCloudRun(est.id, CloudRunOptions.createFrom({
                // Only for all photos: the other choices don't say that names go.
                forgetPeople: forgetPeople && scope === 'all',
                capUSD: est.priced && capValue !== null ? capValue : 0,
                capTokens: !est.priced && capValue !== null ? Math.round(capValue) : 0,
            }));
            onClose();
        } catch (e) {
            reportError('cloudai: start run', e);
            if (OUT_OF_DATE.includes(messageOf(e))) {
                // The next Enter must not spend under numbers that were not read.
                cancel.current?.focus();
                const now = await count(scope);
                if (now) setNews(changes(est, now));
            } else {
                setProblem(messageOf(e));
            }
        }
        setSending(false);
    };

    const skip = () => {
        onClose();
        runLocally(dir).catch(e => {
            reportError('cloudai: analyze on this computer', e);
            toast.show({title: 'AI analysis', detail: `The analysis could not start: ${messageOf(e)}`, kind: 'error'});
        });
    };

    const showSent = async () => {
        if (!est) return;
        try {
            setSent(await loadConsent(est.providerID, photoPath));
        } catch (e) {
            reportError('cloudai: what is sent', e);
            setProblem(messageOf(e));
        }
    };

    const toSettings = (section: 'aiAnalysis' | 'aiProviders') => {
        onClose();
        onOpenSettings(section);
    };

    const n = est ? allowed(est) ?? est.photos : 0;
    const sendLabel = !ready ? 'Send' : est.photos === 0 ? 'Compare photos'
        : `Send ${allowed(est) ? 'about ' : ''}${photos(n)}`;

    const choice = (value: Scope, label: string, of: number | undefined) => (
        <label className={styles.choice}>
            <input type="radio" name="run-scope" checked={scope === value}
                // Not while counting, so that the newest estimate is the one that is kept.
                onChange={() => { if (counting) return; setProblem(null); setNews(''); setScope(value); }} />
            <span>{label}{of === undefined ? '' : ` (${formatCount(of)})`}</span>
        </label>
    );

    const left = (e: CloudRunEstimate) => [
        e.rejected > 0 && `${formatCount(e.rejected)} rejected ${e.rejected === 1 ? 'photo' : 'photos'}`,
        e.videos > 0 && `${formatCount(e.videos)} ${e.videos === 1 ? 'video' : 'videos'}`,
    ].filter(Boolean).join(' and ');

    const limit = (e: CloudRunEstimate): ReactNode => {
        if (cap !== null) {
            return (
                <span className={styles.row}>
                    <span>at most {e.priced ? '$' : ''}</span>
                    <input type="text" inputMode={e.priced ? 'decimal' : 'numeric'} className={styles.amount}
                        aria-label={e.priced ? 'Limit of this run in dollars' : 'Limit of this run in tokens'}
                        aria-invalid={!!capProblem} aria-describedby={capProblem ? 'run-cap-problem' : undefined}
                        value={cap} onChange={event => { setCap(event.target.value); setProblem(null); }}
                        // Only the button that asked for this field leads to it.
                        ref={field => field?.focus()} />
                    {!e.priced && <span>tokens</span>}
                </span>
            );
        }
        return (
            <>
                at most {e.priced ? money(capUSD(e)) : tokenWords(e.capTokens)}{' '}
                <Button size="small" kind="quiet" aria-label="Change the limit of this run"
                    onClick={() => setCap(e.priced ? capUSD(e).toFixed(2) : String(e.capTokens))}>
                    Change
                </Button>
            </>
        );
    };

    const facts = (e: CloudRunEstimate) => {
        const part = allowed(e) ?? e.photos;
        const share = e.photos > 0 ? part / e.photos : 1;
        const month = e.local ? `${tokenWords(e.spentTokens)} tokens used · no cost`
            : e.priced
                ? e.limitUSD > 0 ? `${money(floorCents(e.monthLeftUSD))} of ${money(e.limitUSD)} left`
                    : `${money(e.spentUSD)} spent · no monthly budget`
                : e.limitTokens > 0 ? `${tokenWords(e.monthLeftTokens)} of ${tokenWords(e.limitTokens)} tokens left`
                    : `${tokenWords(e.spentTokens)} tokens spent · no monthly budget`;
        return (
            <dl className={styles.run}>
                <dt>Sent</dt>
                <dd>small copies of {allowed(e) ? 'about ' : ''}{photos(part)}, to {e.provider} ({e.model})</dd>
                <dt>Cost</dt>
                <dd className={styles.amount}>
                    {e.local ? `none: the model runs at ${e.host}`
                        : e.priced ? <>about {aboutDollars(Math.min(e.expectedUSD * share, capUSD(e)))}, {limit(e)}</>
                            : 'CullSnap doesn’t know this model’s price.'}
                </dd>
                <dt>Tokens</dt>
                <dd className={styles.amount}>
                    about {tokenWords(Math.round(e.expectedTokens * share))}
                    {!e.priced && !e.local && <>, {limit(e)}</>}
                </dd>
                <dt>This month</dt>
                <dd className={styles.amount}>{month}</dd>
            </dl>
        );
    };

    const nothing = scope === 'picked' ? 'No picked photo is without a description.'
        : scope === 'shown' ? `No ${only?.selected ? 'selected' : 'shown'} photo is without a description.`
        : scope === 'all' ? 'There are no photos to describe here.' : 'All photos have a description.';

    return (
        <>
            <Dialog guide="paid" askedBy={request.askedBy} title={est?.provider ? `Describe photos with ${est.provider}` : 'Describe photos'}
                size="large"
                onClose={onClose} initialFocus={cancel}
                footer={<>
                    {localReady && request.scope !== 'all' && (
                        <Button kind="quiet" className={styles.skip} onClick={skip}>
                            Skip descriptions and score on this computer only
                        </Button>
                    )}
                    <Button ref={cancel} className={styles.cancel} onClick={onClose}>Cancel</Button>
                    <Button kind="primary" busy={sending} disabled={!ready || !!capProblem} onClick={() => void send()}>
                        {sendLabel}
                    </Button>
                </>}>
                <div className={styles.sheet}>
                    {!(est && IN_SETTINGS.includes(est.reason)) && (
                        <div role="radiogroup" aria-label="Which photos" className={styles.part}>
                            {choice('missing', 'Photos without a description', est?.missingPhotos)}
                            {choice('picked', 'Only picked ones of these', est?.pickedPhotos)}
                            {only && choice('shown', only.selected ? 'Only selected ones of these' : 'Only shown ones of these', est?.shownPhotos)}
                            {choice('all', 'All photos again', est?.allPhotos)}
                        </div>
                    )}
                    {counting && <p role="status">Looking at the folder…</p>}
                    {!counting && est && <>
                        {est.reason === 'nothing' && <p>{nothing}</p>}
                        {est.reason === 'budget' && (
                            <div className={`${styles.outcome} ${styles.warning}`}>
                                <TriangleAlert size={14} strokeWidth={1.5} aria-hidden="true" />
                                <p>
                                    This month’s budget{est.limitUSD > 0 ? ` of ${money(est.limitUSD)}`
                                        : est.limitTokens > 0 ? ` of ${tokenWords(est.limitTokens)} tokens` : ''} is used up.{' '}
                                    <Button size="small" onClick={() => toSettings('aiProviders')}>Change the budget</Button>
                                </p>
                            </div>
                        )}
                        {IN_SETTINGS.includes(est.reason) && (
                            <p>{est.problem}. <Button size="small" onClick={() => toSettings(est.reason === 'aiOff' ? 'aiAnalysis' : 'aiProviders')}>Open settings</Button></p>
                        )}
                        {est.id && <>
                            {facts(est)}
                            {allowed(est) !== null && (
                                <div className={`${styles.outcome} ${styles.warning}`}>
                                    <TriangleAlert size={14} strokeWidth={1.5} aria-hidden="true" />
                                    <p>
                                        This month’s budget leaves room for about {formatCount(est.enough)} of {photos(est.photos)}.
                                        The other {formatCount(est.photos - est.enough)} {scope === 'all' ? 'are not renewed' : 'stay without a description'}.
                                    </p>
                                </div>
                            )}
                            <p>
                                {est.groups > 0 && `Includes about ${formatCount(est.groups)} ${est.groups === 1 ? 'request that compares' : 'requests that compare'} photos of the same person. `}
                                <Button size="small" kind="quiet" onClick={() => void showSent()}>What is sent</Button>
                            </p>
                        </>}
                        {!IN_SETTINGS.includes(est.reason) && <>
                            {est.noModels && (
                                <p className={styles.hint}>
                                    The face and sharpness models aren’t ready, so photos get a description only:
                                    no sharpness, faces or people.
                                    {forgetPeople && scope === 'all' && ' The people you asked to forget are still forgotten, and can’t be found again until the models work.'}
                                </p>
                            )}
                            {est.stale > 0 && (
                                <p className={styles.hint}>
                                    {formatCount(est.stale)} {est.stale === 1 ? 'photo was' : 'photos were'} changed since
                                    the analysis on this computer and {est.stale === 1 ? 'is' : 'are'} left out until the face and sharpness models are downloaded.
                                </p>
                            )}
                            {left(est) && <p className={styles.hint}>Left out: {left(est)}. RAW and JPEG of one shot count once.</p>}
                            {est.otherModel > 0 && (
                                <p className={styles.hint}>
                                    {formatCount(est.otherModel)} {est.otherModel === 1 ? 'was' : 'were'} described by another model.
                                    Scores of different models don’t compare well.
                                </p>
                            )}
                            {est.otherText > 0 && (
                                <p className={styles.hint}>
                                    {formatCount(est.otherText)} {est.otherText === 1 ? 'was' : 'were'} made before you changed your instructions.
                                    {scope !== 'all' && ' Choose “All photos again” to renew them.'}
                                </p>
                            )}
                        </>}
                    </>}
                    {capProblem && <div id="run-cap-problem" role="alert" className={styles.failed}>{capProblem}</div>}
                    {problem && <div role="alert" className={styles.failed}>{problem}</div>}
                    <p role="status" className={styles.warning}>{news}</p>
                </div>
            </Dialog>
            {sent && <ProviderConsent readOnly request={sent} onAgree={async () => {}} onCancel={() => setSent(null)} />}
        </>
    );
}

/** What a paid run used, as ai:complete tells it (AIPaidResult). */
export interface PaidResult {
    priced: boolean;
    spentUSD: number;
    spentTokens: number;
    /** "run" or "month" if it stopped at that limit. */
    limit: string;
    /** Photos of the run still without a description. */
    left: number;
}

/** What the end of a paid run says, or '' if there is nothing to tell. */
export function endText(paid: PaidResult, described: number): string {
    const rest = paid.left > 0 ? ` ${photos(paid.left)} ${paid.left === 1 ? 'is' : 'are'} left.` : '';
    const what = paid.limit === 'run' ? `Stopped at the limit of this run.${rest}`
        : paid.limit === 'month' ? `This month’s budget is reached.${rest}`
            : described > 0 ? `${photos(described)} described.` : '';
    const spent = paid.priced
        ? paid.spentUSD > 0 ? `${aboutDollars(paid.spentUSD).replace(/^l/, 'L')} spent.` : ''
        : paid.spentTokens > 0 ? `${tokenWords(paid.spentTokens)} tokens used.` : '';
    return [what, spent].filter(Boolean).join(' ');
}

/** The run sheet while a run is asked about, and what a paid run used once it ends. */
export function RunSheetHost({photoPath, narrowed, onOpenSettings}: {photoPath: string; narrowed?: Narrowed; onOpenSettings: RunSheetProps['onOpenSettings']}) {
    const request = useRunSheetRequest();
    useBackendEvent('ai:complete', (data: {described?: number; paid?: PaidResult} | undefined) => {
        const text = data?.paid ? endText(data.paid, data.described ?? 0) : '';
        if (text) toast.show({title: 'AI analysis', detail: text, kind: 'info', duration: 10_000});
    });
    // The request is kept outside React, so it goes with the window that showed it.
    useEffect(() => closeRunSheet, []);
    return request && (
        <RunSheet key={`${request.dir}|${request.scope}`} request={request} photoPath={photoPath} narrowed={narrowed}
            onOpenSettings={onOpenSettings} onClose={closeRunSheet} />
    );
}
