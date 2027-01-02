import {act, cleanup, render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {afterEach, expect, it, vi} from 'vitest';
import * as backend from '../../wailsjs/go/app/App';
import {clearConversation, receiveState, setDirect} from './assistantStore';
import {MarkingNow} from './MarkingNow';

vi.mock('../../wailsjs/go/app/App');

afterEach(cleanup);

it('says who marks by itself while a turn runs, and stops it', async () => {
    vi.mocked(backend.CancelAssistantTurn).mockResolvedValue(undefined as never);
    render(<MarkingNow assistants={[{id: 'codex', name: 'Codex'}]} />);
    act(() => {
        clearConversation({agent: 'codex', folder: '/s'});
        receiveState({state: 'working'} as never);
    });
    expect(screen.queryByText(/is marking photos/)).toBeNull();
    act(() => setDirect(true));
    expect(screen.getByText(/is marking photos/).textContent).toContain('Codex is marking photos');
    await userEvent.click(screen.getByRole('button', {name: 'Stop'}));
    expect(backend.CancelAssistantTurn).toHaveBeenCalled();
    act(() => receiveState({state: 'ready'} as never));
    expect(screen.queryByText(/is marking photos/)).toBeNull();
});
