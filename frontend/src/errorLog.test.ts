import { beforeEach, describe, expect, it, vi } from 'vitest';
import { LogFrontendError } from '../wailsjs/go/app/App';

vi.mock('../wailsjs/go/app/App');

// Each test loads the module again, so that earlier reports do not count against it.
async function load() {
    vi.resetModules();
    return await import('./errorLog');
}

beforeEach(() => {
    vi.mocked(LogFrontendError).mockResolvedValue(undefined);
    vi.spyOn(console, 'warn').mockImplementation(() => {});
});

describe('reportError', () => {
    it('sends the name, message and stacks of an error', async () => {
        const { reportError } = await load();
        const error = new TypeError('no photo');
        error.stack = 'at Grid';

        reportError('render', error, 'in Viewer');

        expect(LogFrontendError).toHaveBeenCalledWith('render', 'TypeError: no photo', 'at Grid\nin Viewer');
    });

    it('reports a repeated error once and stops after 50 different ones', async () => {
        const { reportError } = await load();
        reportError('uncaught', 'again');
        reportError('uncaught', 'again');
        expect(LogFrontendError).toHaveBeenCalledOnce();

        for (let i = 0; i < 100; i++) reportError('uncaught', `error ${i}`);
        expect(LogFrontendError).toHaveBeenCalledTimes(50);
    });

    it('does not throw when the log cannot be written', async () => {
        const { reportError } = await load();
        vi.mocked(LogFrontendError).mockImplementationOnce(() => { throw new Error('no binding'); });
        expect(() => reportError('uncaught', 'a')).not.toThrow();

        vi.mocked(LogFrontendError).mockRejectedValueOnce(new Error('closed'));
        reportError('uncaught', 'b');
        await vi.waitFor(() => expect(console.warn).toHaveBeenCalledTimes(2));
    });
});

describe('watchForErrors', () => {
    it('reports uncaught errors and unhandled rejections until stopped', async () => {
        const { watchForErrors } = await load();
        const stop = watchForErrors();

        window.dispatchEvent(new ErrorEvent('error', { message: 'script failed' }));
        // jsdom has no PromiseRejectionEvent.
        window.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason: 'save failed' }));
        stop();
        window.dispatchEvent(new ErrorEvent('error', { message: 'after stop' }));

        expect(vi.mocked(LogFrontendError).mock.calls.map(call => call.slice(0, 2))).toEqual([
            ['uncaught', 'script failed'],
            ['unhandled rejection', 'save failed'],
        ]);
    });
});

describe('watchForErrors and the content security policy', () => {
    it('reports what was blocked, without the secret of the media server', async () => {
        const { watchForErrors } = await load();
        const stop = watchForErrors();

        document.dispatchEvent(Object.assign(new Event('securitypolicyviolation'), {
            violatedDirective: 'img-src', blockedURI: 'http://127.0.0.1:9/media?token=secret',
        }));
        stop();

        expect(LogFrontendError).toHaveBeenCalledWith(
            'content security policy', 'img-src blocked http://127.0.0.1:9/media', '');
    });
});
