import { useState, useEffect, useRef } from 'react';
import { ExternalLink } from 'lucide-react';
import { GetAboutInfo, CheckForUpdate } from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import { Logo } from '../ui/Logo/Logo';
import { Licences } from './Licences';
import styles from './AboutModal.module.css';

interface Contributor {
    name: string;
    github: string;
    role: string;
    bio: string;
    avatar: string;
}

interface AboutData {
    version: string;
    goVersion: string;
    wailsVersion: string;
    sqliteVersion: string;
    ffmpegVersion: string;
    license: string;
    repo: string;
    contributors: Contributor[];
}

interface AboutModalProps {
    onClose: () => void;
}

export function AboutModal({ onClose }: AboutModalProps) {
    const [about, setAbout] = useState<AboutData | null>(null);
    const [checking, setChecking] = useState(false);
    const [checkResult, setCheckResult] = useState<string | null>(null);
    const checkTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const awaitingUpdateRef = useRef(false);

    useEffect(() => {
        GetAboutInfo().then(setAbout).catch(console.error);
    }, []);

    // Ends the wait for an answer to "Check for updates".
    const finishCheck = (result: string | null) => {
        awaitingUpdateRef.current = false;
        setChecking(false);
        setCheckResult(result);
        if (checkTimerRef.current) clearTimeout(checkTimerRef.current);
    };

    useBackendEvent('update:available', () => {
        if (awaitingUpdateRef.current) finishCheck(null); // The toast shows it
    });
    useBackendEvent('update:error', (data: { message: string }) => {
        if (awaitingUpdateRef.current) finishCheck(data.message);
    });

    const handleCheckForUpdate = () => {
        awaitingUpdateRef.current = true;
        setChecking(true);
        setCheckResult(null);

        // Fallback: if no events fire within 8s, assume up to date
        checkTimerRef.current = setTimeout(() => finishCheck('You\'re up to date!'), 8000);

        CheckForUpdate().catch(err => finishCheck(`Check failed: ${err}`));
    };

    useEffect(() => {
        return () => {
            if (checkTimerRef.current) clearTimeout(checkTimerRef.current);
        };
    }, []);

    return (
        // Nothing closes it while the facts are still loading.
        <Dialog guide="updates" title="About CullSnap" dismissible={about !== null} onClose={onClose}>
            {!about ? <p className={styles.secondary}>Loading...</p> : (
                <div className={styles.sections}>
                    {/* App Info */}
                    <section className={styles.app}>
                        <Logo size={72} />
                        <h3 className={styles.name}>CullSnap</h3>
                        <p className={styles.motto}>Your photos, curated with precision.</p>
                        <span className={styles.secondary}>{about.version}</span>
                        <div className={styles.check}>
                            {/* Busy, not disabled, so that the focus stays. */}
                            <Button size="small" onClick={handleCheckForUpdate} busy={checking}>
                                {checking ? 'Checking…' : 'Check for Updates'}
                            </Button>
                            {checkResult && <p className={styles.result}>{checkResult}</p>}
                        </div>
                        <div className={styles.links}>
                            <a href={about.repo} target="_blank" rel="noopener noreferrer" className={styles.link}>
                                <ExternalLink size={12} /> GitHub
                            </a>
                            <span className={styles.license}>{about.license}</span>
                        </div>
                    </section>

                    {/* Tech Stack */}
                    <section>
                        <h3 className={styles.heading}>Tech stack</h3>
                        <div className={styles.facts}>
                            <span>Go</span><span>{about.goVersion}</span>
                            <span>Wails</span><span>{about.wailsVersion}</span>
                            <span>SQLite</span><span>{about.sqliteVersion}</span>
                            <span>FFmpeg</span><span>{about.ffmpegVersion}</span>
                        </div>
                    </section>

                    {/* Contributors */}
                    <section>
                        <h3 className={styles.heading}>Contributors</h3>
                        <div className={styles.people}>
                            {about.contributors.map((c) => (
                                <div key={c.github} className={styles.person}>
                                    <img src={c.avatar} alt={c.name} className={styles.avatar} />
                                    <div className={styles.details}>
                                        <div className={styles.who}>
                                            <a href={`https://github.com/${c.github}`} target="_blank" rel="noopener noreferrer" className={styles.personName}>
                                                {c.name}
                                            </a>
                                            <span className={styles.role}>{c.role}</span>
                                        </div>
                                        <p className={styles.bio}>{c.bio}</p>
                                    </div>
                                </div>
                            ))}
                        </div>
                    </section>

                    <Licences />
                </div>
            )}
        </Dialog>
    );
}
