// The line at the foot of the window while an assistant marks by itself, so that
// it shows, and can be stopped, also when the inspector is closed.
import {CancelAssistantTurn} from '../../wailsjs/go/app/App';
import {reportError} from '../errorLog';
import {Button} from '../ui/Button/Button';
import {useMarking} from './assistantStore';

export function MarkingNow({assistants}: {assistants: readonly {id: string; name: string}[]}) {
    const id = useMarking();
    if (id === null) return null;
    const name = assistants.find(a => a.id === id)?.name ?? 'The assistant';
    return (
        <span>
            {name} is marking photos{' '}
            <Button size="small" kind="quiet" onClick={() => void CancelAssistantTurn().catch(e => reportError('assistant: stop', e))}>
                Stop
            </Button>
        </span>
    );
}
