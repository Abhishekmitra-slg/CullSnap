import { GetMediaURL } from '../wailsjs/go/app/App';

let base = '';

// loadMediaURL asks the app for the address of its media server. It has to finish before
// the first photo is shown. The address holds a secret that keeps other pages out, so do
// not log it.
export async function loadMediaURL(): Promise<void> {
    base = await GetMediaURL();
}

// mediaURL returns the address of a photo, video or thumbnail on this computer.
export function mediaURL(path: string): string {
    return `${base}&path=${encodeURIComponent(path)}`;
}
