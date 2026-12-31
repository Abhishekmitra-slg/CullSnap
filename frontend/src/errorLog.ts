import { LogFrontendError } from '../wailsjs/go/app/App';

// An error in a loop, such as one thrown on every redraw, must not fill the log.
const MAX_REPORTS = 50;
const reported = new Set<string>();

// reportError writes an error of the interface to the app log. It never throws: a
// failure here would be reported again, without end.
export function reportError(source: string, error: unknown, componentStack = ''): void {
    try {
        const message = error instanceof Error ? `${error.name}: ${error.message}` : String(error);
        const stack = [error instanceof Error ? error.stack : '', componentStack].filter(Boolean).join('\n');
        const key = `${source}\n${message}`;
        if (reported.has(key) || reported.size >= MAX_REPORTS) return;
        reported.add(key);
        LogFrontendError(source, message, stack).catch(logFailure);
    } catch (e) {
        // The binding is missing outside the app, for example with only the dev server.
        logFailure(e);
    }
}

function logFailure(e: unknown) {
    console.warn('[errorLog] could not write to the app log:', e);
}

// The addresses of the media server carry its secret after the "?".
const withoutQuery = (uri: string) => uri.split(/[?#]/)[0];

// watchForErrors reports the errors that no code caught. It returns a function that stops
// watching. Errors while rendering do not arrive here: ErrorBoundary reports those.
export function watchForErrors(): () => void {
    const onError = (event: ErrorEvent) => reportError('uncaught', event.error ?? event.message);
    const onRejection = (event: PromiseRejectionEvent) => reportError('unhandled rejection', event.reason);
    // What the content security policy blocks would otherwise fail without a trace.
    const onBlocked = (event: SecurityPolicyViolationEvent) =>
        reportError('content security policy', `${event.violatedDirective} blocked ${withoutQuery(event.blockedURI)}`);
    window.addEventListener('error', onError);
    window.addEventListener('unhandledrejection', onRejection);
    document.addEventListener('securitypolicyviolation', onBlocked);
    return () => {
        document.removeEventListener('securitypolicyviolation', onBlocked);
        window.removeEventListener('error', onError);
        window.removeEventListener('unhandledrejection', onRejection);
    };
}
