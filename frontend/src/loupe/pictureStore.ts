/** A picture that is asked for, decoded, or could not be decoded. */
export type PictureState = 'loading' | 'ready' | 'failed';

/**
 * Holds the decoded pictures of the large view outside the page, so that one can
 * be drawn without a blank frame, and frees those that are no longer wanted. The
 * addresses hold a secret, so none is logged.
 */
export class PictureStore {
    private pictures = new Map<string, { image: HTMLImageElement; state: PictureState }>();
    private listeners = new Set<() => void>();
    private version = 0;

    subscribe = (listener: () => void) => {
        this.listeners.add(listener);
        return () => { this.listeners.delete(listener); };
    };

    /** Changes whenever the state of a picture does. */
    getVersion = () => this.version;

    state(url: string): PictureState | undefined {
        return this.pictures.get(url)?.state;
    }

    /**
     * Asks for the pictures of load, and frees every picture that is in neither
     * list, which also gives up its download.
     */
    keep(load: string[], alsoKeep: string[] = []) {
        const wanted = new Set([...load, ...alsoKeep]);
        for (const [url, { image }] of this.pictures) {
            if (wanted.has(url)) continue;
            this.pictures.delete(url);
            image.src = '';
        }
        for (const url of load) {
            if (this.pictures.has(url)) continue;
            const image = new Image();
            // jsdom has no decode.
            if (!image.decode) return;
            const picture = { image, state: 'loading' as PictureState };
            this.pictures.set(url, picture);
            image.src = url;
            const settle = (state: PictureState) => () => {
                // A picture that was freed meanwhile says nothing.
                if (this.pictures.get(url) !== picture) return;
                picture.state = state;
                this.version++;
                this.listeners.forEach(listener => listener());
            };
            image.decode().then(settle('ready'), settle('failed'));
        }
    }
}
