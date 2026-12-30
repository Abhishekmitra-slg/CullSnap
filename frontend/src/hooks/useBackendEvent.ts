import { useEffect, useEffectEvent } from 'react';
import { EventsOn } from '../../wailsjs/runtime/runtime';

/**
 * Listens for an event of the backend while the component is shown. The handler
 * may read the current props and state; a new one does not register again.
 *
 * It removes only its own listener. Wails' EventsOff removes those of every
 * component for that event, so closing one dialog silenced the others.
 */
export function useBackendEvent<T = any>(name: string, handler: (data: T) => void): void {
    const onEvent = useEffectEvent(handler);
    useEffect(() => EventsOn(name, (data: T) => onEvent(data)), [name]);
}
