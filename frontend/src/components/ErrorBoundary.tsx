import { Component, ErrorInfo, ReactNode } from 'react';
import { OpenLog } from '../../wailsjs/go/app/App';
import { reportError } from '../errorLog';

interface ErrorBoundaryProps {
    children: ReactNode;
}

interface ErrorBoundaryState {
    error: Error | null;
}

/**
 * Shows a message when rendering fails. Without it React removes the whole interface and
 * leaves a blank window. It is a class because React has no hook for catching render errors.
 */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
    state: ErrorBoundaryState = { error: null };

    static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
        return { error: error instanceof Error ? error : new Error(String(error)) };
    }

    componentDidCatch(error: Error, info: ErrorInfo) {
        console.error('[ui] the interface crashed:', error, info.componentStack);
        reportError('render', error, info.componentStack ?? '');
    }

    render() {
        const { error } = this.state;
        if (!error) return this.props.children;
        return (
            <div
                role="alert"
                style={{
                    height: '100vh', display: 'flex', flexDirection: 'column', gap: 12,
                    alignItems: 'center', justifyContent: 'center', padding: 24, textAlign: 'center',
                    color: 'var(--text-primary)',
                }}
            >
                <h2>Something went wrong</h2>
                <p>Reload to continue. Your photos have not been changed by this error.</p>
                <p style={{ color: 'var(--text-secondary)', fontSize: 'var(--font-13)', maxWidth: 560 }}>{error.message}</p>
                <div style={{ display: 'flex', gap: 8 }}>
                    <button className="btn btn-gradient" onClick={() => window.location.reload()}>Reload</button>
                    <button className="btn" onClick={() => { void OpenLog(); }}>Open log</button>
                </div>
            </div>
        );
    }
}
