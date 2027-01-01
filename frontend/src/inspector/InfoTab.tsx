import { useEffect, useState, type ReactNode } from 'react';
import { Sparkles } from 'lucide-react';
import { GetStaleVLMStatus } from '../../wailsjs/go/app/App';
import type {PhotoDetails} from '../backend';
import { reportError } from '../errorLog';
import { REST_MS, useRested } from '../loupe/usePictures';
import { Button } from '../ui/Button/Button';
import { AIHistory } from './AIHistory';
import { Histogram } from './Histogram';
import { makerText, sameDay } from './history';
import { firstSentence, reasonFor } from './reason';
import { usePhotoDetails } from './usePhotoDetails';
import styles from './InfoTab.module.css';

export interface InfoTabProps {
    /** The current photo, or ''. */
    path: string;
    isRAW?: boolean;
    isVideo?: boolean;
    /** Whether the tab is on screen. Nothing is loaded for one that is not. */
    open: boolean;
    /** Changes when what is known about the photo has changed. */
    revision: string;
    /** Whether analysis works on this system. */
    aiEnabled: boolean;
    onReanalyze: () => void;
    onOpenAISettings: () => void;
}

/** What is known about the current photo: how it is exposed, its file, and what the AI thinks. */
export function InfoTab(props: InfoTabProps) {
    const { path, open, revision, isRAW, isVideo } = props;
    const { details, failed } = usePhotoDetails(open ? path : '', revision);
    const outdated = useOutdated(open && !!details?.ai, revision);
    // Counting decodes the photo, so not for the ones that a held arrow key passes.
    const rested = useRested(path, REST_MS);

    if (!path) return <div className={styles.info}><p className={styles.quiet}>No photo selected</p></div>;
    return (
        <div className={styles.info}>
            {/* Its own request, so that it shows without waiting for the rest. */}
            {open && rested && !isVideo && <Histogram path={path} raw={!!isRAW} />}
            {failed && <p className={styles.quiet}>The details of this photo could not be read.</p>}
            {details && (
                <>
                    {!isVideo && <Camera details={details} />}
                    <File details={details} />
                    {!isVideo && <Opinion {...props} details={details} outdated={outdated} />}
                    {/* Its own key, so that it is closed again at the next photo. */}
                    {!isVideo && <AIHistory key={details.path} path={details.path} revision={revision} />}
                </>
            )}
        </div>
    );
}

/** Whether descriptions were written with older instructions than today's. */
function useOutdated(open: boolean, revision: string): boolean {
    const [outdated, setOutdated] = useState(false);
    useEffect(() => {
        if (!open) return;
        let cancelled = false;
        (async () => {
            try {
                const status = await GetStaleVLMStatus();
                if (!cancelled) setOutdated(!!status?.stale);
            } catch (e) {
                reportError('outdated descriptions', e);
            }
        })();
        return () => { cancelled = true; };
    }, [open, revision]);
    return outdated;
}

function Camera({ details }: { details: PhotoDetails }) {
    const rows = [
        ['Camera', details.camera],
        ['Lens', details.lens],
        ['ISO', details.iso],
        ['Aperture', details.aperture],
        ['Shutter', details.shutter],
    ].filter(([, value]) => value);
    return (
        <Section title="Camera">
            {rows.length > 0 ? <Rows rows={rows} /> : <p className={styles.quiet}>No camera details in the file.</p>}
        </Section>
    );
}

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

/** A local time without a zone, such as "2026-05-01T14:03:09.25", in the system's words. */
function formatTime(local: string): string {
    const time = new Date(local);
    return Number.isNaN(time.getTime()) ? local : dateFormat.format(time);
}

const RATING_FILE: Record<string, string> = {
    saved: 'Stars are saved beside the file.',
    waiting: 'Saving the stars beside the file…',
    failed: 'The stars could not be saved beside the file.',
    conflict: 'The file beside the photo has other stars.',
    unsaved: 'The stars are not saved beside the file yet.',
};

function File({ details }: { details: PhotoDetails }) {
    const rows = [
        ['Name', details.name],
        ['Size', `${(details.size / 1024 / 1024).toFixed(1)} MB`],
        ['Dimensions', details.width > 0 ? `${details.width} × ${details.height}` : ''],
        [details.dateFromFile ? 'File date' : 'Taken', formatTime(details.takenAt)],
        ['Folder', details.folder],
    ].filter(([, value]) => value);
    const rating = RATING_FILE[details.ratingFile];
    return (
        <Section title="File">
            <Rows rows={rows} />
            {rating && <p className={details.ratingFile === 'failed' ? styles.problem : styles.quiet}>{rating}</p>}
        </Section>
    );
}

type OpinionProps = InfoTabProps & { details: PhotoDetails; outdated: boolean };

function Opinion({ details, aiEnabled, outdated, onReanalyze, onOpenAISettings }: OpinionProps) {
    const ai = details.ai;
    let content: ReactNode;
    if (ai) {
        content = (
            <>
                <p className={styles.total}><strong>{Math.round(ai.overall * 100)}</strong> / 100</p>
                {/* Text of the model: React shows it as text, never as markup. */}
                <p className={styles.reason}>{reasonFor(ai)}</p>
                <Results ai={ai} />
                {outdated && aiEnabled && (
                    <div className={styles.note}>
                        <p>Descriptions are out of date.</p>
                        <Button size="small" onClick={onReanalyze}>Re-analyze</Button>
                    </div>
                )}
            </>
        );
    } else if (aiEnabled) {
        content = <p className={styles.quiet}>Not analyzed</p>;
    } else {
        content = (
            <div className={styles.note}>
                <p>AI analysis is off.</p>
                <Button size="small" onClick={onOpenAISettings}>AI settings</Button>
            </div>
        );
    }
    return (
        <Section title="AI opinion" className={styles.ai} icon={<Sparkles size={14} strokeWidth={1.5} aria-hidden />}>
            {content}
        </Section>
    );
}

type Opinions = NonNullable<PhotoDetails['ai']>;

/**
 * The parts of an opinion under one quiet heading for their maker. Where a
 * provider wrote the description, what it says and what was measured on this
 * computer stand apart, each under its own name.
 */
function Results({ ai }: { ai: Opinions }) {
    const { measured, described } = ai;
    const [, more] = firstSentence(ai.description);
    const eyes = ai.eyesClosed > 0 && (
        <p className={styles.reason}>
            Eyes may be closed on {ai.eyesClosed} of {ai.faces} {ai.faces === 1 ? 'face' : 'faces'}.
        </p>
    );
    const written = more && <p className={styles.quiet}>{more}</p>;
    const issues = ai.issues.length > 0 && (
        <ul className={styles.issues} aria-label="Issues">
            {ai.issues.map((issue, i) => <li key={i}>{issue}</li>)}
        </ul>
    );
    const bars = (parts: [string, number][]) =>
        parts.filter(([, value]) => value > 0).map(([label, value]) => <Bar key={label} label={label} value={value} />);
    const look: [string, number][] = [['Aesthetic', ai.aesthetic], ['Composition', ai.composition]];
    const sharpness: [string, number][] = [['Sharpness', ai.sharpness], ['Face sharpness', ai.face]];
    // A photo that was only described was never checked for faces.
    const faces = (ai.faces > 0 || ai.sharpness > 0) && `${ai.faces} ${ai.faces === 1 ? 'face' : 'faces'}`;

    if (described && described.kind !== 'own') {
        return (
            <>
                <p className={styles.maker}>{makerText(described)}</p>
                {bars(look)}
                {written}
                {issues}
                {ai.scene && <p className={styles.quiet}>{ai.scene}</p>}
                {measured && (
                    <>
                        <p className={styles.maker}>{makerText(measured)}</p>
                        {bars(sharpness)}
                        {eyes}
                        {faces && <p className={styles.quiet}>{faces}</p>}
                    </>
                )}
            </>
        );
    }
    // Both on this computer: one heading. It has a date only if that date is true of both.
    const maker = measured && described && !sameDay(measured.at, described.at)
        ? { ...measured, at: 0 }
        : measured ?? described;
    return (
        <>
            {maker && <p className={styles.maker}>{makerText(maker)}</p>}
            {eyes}
            {bars([...look, ...sharpness])}
            {written}
            {issues}
            <p className={styles.quiet}>{[faces, ai.scene].filter(Boolean).join(' · ')}</p>
            {ai.describedBy && <p className={styles.quiet}>Description by {ai.describedBy}</p>}
        </>
    );
}

function Section({ title, icon, className = '', children }: { title: string; icon?: ReactNode; className?: string; children: ReactNode }) {
    return (
        <section className={`${styles.section} ${className}`} aria-label={title}>
            <h3 className={styles.title}>{icon}{title}</h3>
            {children}
        </section>
    );
}

function Rows({ rows }: { rows: string[][] }) {
    return (
        <dl className={styles.rows}>
            {rows.map(([label, value]) => (
                <div key={label} className={styles.row}>
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                </div>
            ))}
        </dl>
    );
}

function Bar({ label, value }: { label: string; value: number }) {
    const percent = Math.round(Math.min(1, value) * 100);
    return (
        <div className={styles.bar}>
            <span>{label}</span>
            {/* The number beside it says the same, so the track is for the eye only. */}
            <span className={styles.track} aria-hidden><span className={styles.fill} style={{ width: `${percent}%` }} /></span>
            <span className={styles.value}>{percent}</span>
        </div>
    );
}
