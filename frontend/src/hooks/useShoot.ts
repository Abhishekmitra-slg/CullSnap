import { useActivePhoto } from './useActivePhoto';
import { useFolder, type FolderLoad } from './useFolder';
import { useMarks } from './useMarks';

/** What else has to follow a folder load. */
export interface ShootSteps {
    /** Clears what belonged to the folder before, ahead of the scan. */
    onOpen: () => void;
    restoreDuplicates: (load: FolderLoad) => Promise<void>;
}

/** Puts the open folder, the marks on its photos and the active photo together. */
export function useShoot({ onOpen, restoreDuplicates }: ShootSteps) {
    const folder = useFolder();
    const marks = useMarks(folder.dir);
    const active = useActivePhoto();

    // The order of a folder load. Each step checks itself that no newer load has started.
    const openFolder = async (dir: string) => {
        onOpen();
        const load = await folder.scan(dir);
        if (!load) return;
        try {
            await marks.restore(load);
            if (load.isStale()) return;
            active.show(load.photos()[0] ?? null);
            await restoreDuplicates(load);
            if (load.isStale()) return;
            await folder.finish(load);
        } catch (e) {
            folder.fail(load, e);
        }
    };

    return { folder, marks, active, openFolder };
}
