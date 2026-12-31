import type { DuplicateProgress as Progress } from '../hooks/useDuplicates';

interface DuplicateProgressProps {
    progress: Progress | null;
    elapsed: string;
    timeLeft: string | null;
    onCancel: () => void;
}

/** Covers the window while duplicates are searched, moved or restored. */
export function DuplicateProgress({ progress, elapsed, timeLeft, onCancel }: DuplicateProgressProps) {
    return (
        <div className="dedupe-progress-overlay glass-panel flex flex-col items-center justify-center p-4 rounded-none border-0"
             role="dialog" aria-modal="true" aria-label="Finding duplicates"
             style={{ position: 'fixed', top: 0, left: 0, right: 0, bottom: 0, zIndex: 'var(--layer-dialog)' }}>

            {/* Animated scanner */}
            <div className="scanner-animation">
                <div className="scanner-beam"></div>
            </div>

            {/* Stage message with pulsing indicator */}
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
                <div style={{
                    width: 8, height: 8, borderRadius: '50%',
                    background: 'var(--accent)',
                    animation: 'pulse 1.5s ease-in-out infinite',
                }} />
                <h2 style={{
                    color: 'var(--text-primary)',
                    fontSize: 'var(--font-20)',
                    fontWeight: 600,
                    margin: 0,
                }}>
                    {progress?.message || 'Preparing...'}
                </h2>
            </div>

            {/* Progress bar */}
            {progress && progress.total > 0 && (
                <>
                    <div className="progress-bar-container-large">
                        <div className="progress-bar-fill-large" style={{
                            width: `${Math.min(100, (progress.current / progress.total) * 100)}%`,
                            transition: 'width 0.3s ease-out',
                        }} />
                    </div>
                    <p style={{ color: 'var(--text-secondary)', fontSize: 'var(--font-13)', margin: '6px 0 0' }}>
                        {progress.current} / {progress.total}
                    </p>
                </>
            )}

            {/* Elapsed time + ETA */}
            <p style={{ color: 'var(--text-muted, var(--text-secondary))', fontSize: 'var(--font-12)', margin: '4px 0 16px', fontStyle: 'italic' }}>
                {elapsed}{timeLeft ? ` · ${timeLeft}` : ''}
            </p>

            <button className="btn btn-primary" style={{ backgroundColor: 'var(--color-danger)', borderColor: 'var(--color-danger)', color: 'var(--color-on-danger)', padding: '8px 24px' }} onClick={onCancel}>
                Cancel
            </button>
        </div>
    );
}
