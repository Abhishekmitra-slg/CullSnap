import { useState, useEffect, useRef } from 'react';
import { X, ExternalLink, Loader } from 'lucide-react';
import { GetAboutInfo, CheckForUpdate } from '../../wailsjs/go/app/App';
import { useBackendEvent } from '../hooks/useBackendEvent';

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

    if (!about) {
        return (
            <div className="settings-overlay">
                <div className="settings-modal glass-panel" role="dialog" aria-modal="true" aria-label="About CullSnap">
                    <p style={{ color: 'var(--text-secondary)' }}>Loading...</p>
                </div>
            </div>
        );
    }

    return (
        <div className="settings-overlay" onClick={onClose}>
            <div className="settings-modal glass-panel" role="dialog" aria-modal="true" aria-label="About CullSnap" onClick={e => e.stopPropagation()} style={{ maxWidth: 520 }}>
                <div className="settings-header">
                    <h2>About CullSnap</h2>
                    <button className="btn icon-btn" onClick={onClose}><X size={16} /></button>
                </div>

                {/* App Info */}
                <section className="settings-section">
                    <div style={{ textAlign: 'center', marginBottom: 16 }}>
                        <h3 style={{ fontSize: 'var(--font-20)', margin: '0 0 4px' }}>CullSnap</h3>
                        <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: '0 0 4px', fontStyle: 'italic' }}>Your photos, curated with precision.</p>
                        <span style={{ fontSize: 'var(--font-13)', color: 'var(--text-secondary)' }}>
                            {about.version}
                        </span>
                        <div style={{ marginTop: 8 }}>
                            <button
                                className="btn outline"
                                style={{ fontSize: 'var(--font-12)', padding: '4px 12px', display: 'inline-flex', alignItems: 'center', gap: 6 }}
                                onClick={handleCheckForUpdate}
                                disabled={checking}
                            >
                                {checking && <Loader size={12} className="spin" />}
                                {checking ? 'Checking…' : 'Check for Updates'}
                            </button>
                            {checkResult && (
                                <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: '6px 0 0' }}>
                                    {checkResult}
                                </p>
                            )}
                        </div>
                    </div>
                    <div style={{ display: 'flex', gap: 12, justifyContent: 'center', marginBottom: 8 }}>
                        <a
                            href={about.repo}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="btn outline"
                            style={{ fontSize: 'var(--font-12)', padding: '4px 12px', display: 'flex', alignItems: 'center', gap: 4 }}
                        >
                            <ExternalLink size={12} /> GitHub
                        </a>
                        <span className="btn outline" style={{ fontSize: 'var(--font-12)', padding: '4px 12px', cursor: 'default' }}>
                            {about.license}
                        </span>
                    </div>
                </section>

                {/* Tech Stack */}
                <section className="settings-section">
                    <h3>Tech Stack</h3>
                    <div className="settings-info-grid">
                        <span>Go</span><span>{about.goVersion}</span>
                        <span>Wails</span><span>{about.wailsVersion}</span>
                        <span>SQLite</span><span>{about.sqliteVersion}</span>
                        <span>FFmpeg</span><span>{about.ffmpegVersion}</span>
                    </div>
                </section>

                {/* Contributors */}
                <section className="settings-section">
                    <h3>Contributors</h3>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                        {about.contributors.map((c) => (
                            <div
                                key={c.github}
                                style={{
                                    display: 'flex',
                                    gap: 12,
                                    alignItems: 'flex-start',
                                    padding: 10,
                                    borderRadius: 8,
                                    background: 'var(--color-surface)',
                                }}
                            >
                                <img
                                    src={c.avatar}
                                    alt={c.name}
                                    style={{ width: 40, height: 40, borderRadius: '50%', flexShrink: 0 }}
                                />
                                <div style={{ minWidth: 0 }}>
                                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                                        <a
                                            href={`https://github.com/${c.github}`}
                                            target="_blank"
                                            rel="noopener noreferrer"
                                            style={{ fontWeight: 600, fontSize: 'var(--font-13)', color: 'var(--text-primary)', textDecoration: 'none' }}
                                        >
                                            {c.name}
                                        </a>
                                        <span style={{
                                            fontSize: 'var(--font-11)',
                                            padding: '1px 6px',
                                            borderRadius: 4,
                                            background: 'var(--color-hover)',
                                            color: 'var(--color-ai)',
                                        }}>
                                            {c.role}
                                        </span>
                                    </div>
                                    <p style={{ fontSize: 'var(--font-12)', color: 'var(--text-secondary)', margin: '4px 0 0', lineHeight: 1.4 }}>
                                        {c.bio}
                                    </p>
                                </div>
                            </div>
                        ))}
                    </div>
                </section>
            </div>
        </div>
    );
}
