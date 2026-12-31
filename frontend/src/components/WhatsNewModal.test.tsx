import { cleanup } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as App from '../../wailsjs/go/app/App';
import { expectFocusReturn } from '../focusReturn.testing';
import { WhatsNewModal } from './WhatsNewModal';

vi.mock('../../wailsjs/go/app/App');

afterEach(cleanup);
beforeEach(() => {
    vi.mocked(App.GetChangelogForCurrentVersion).mockResolvedValue('## [1.0.0] - 2026-01-01\n\n### Features\n\n- One.');
    vi.mocked(App.AcknowledgeWhatsNew).mockResolvedValue();
});

describe('WhatsNewModal', () => {
    it.each(['Dismiss', 'Close'])('is acknowledged by %s, which gives the focus back', async button => {
        vi.mocked(App.AcknowledgeWhatsNew).mockClear();
        await expectFocusReturn(close => <WhatsNewModal onClose={close} />, button);
        expect(App.AcknowledgeWhatsNew).toHaveBeenCalledOnce();
    });
});
