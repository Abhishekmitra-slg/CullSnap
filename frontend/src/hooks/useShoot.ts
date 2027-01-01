import { newChoice } from './latestChoice';
import { OpenFolderInFinder, SelectDirectory } from '../../wailsjs/go/app/App';
import { app, model } from '../../wailsjs/go/models';
import { useActivePhoto } from './useActivePhoto';
import { useDuplicates } from './useDuplicates';
import { useFolder } from './useFolder';
import { useMarks } from './useMarks';
import { usePhotoDates } from './usePhotoDates';

/** Puts the open folder, the marks on its photos, the active photo and the duplicates together. */
export function useShoot() {
    const active = useActivePhoto();
    const folder = useFolder(active.follow);
    const marks = useMarks(folder.photosDir);
    const duplicates = useDuplicates(folder, active, marks.history);
    const dates = usePhotoDates();

    // The order of a folder load. Each step checks itself that no newer load has started.
    const openFolder = async (dir: string) => {
        newChoice();
        duplicates.dismissNotice(); // it is about the previous folder
        const load = await folder.scan(dir);
        if (!load) return;
        // Not waited for: the list is in name order until the times are there.
        const missingDates = dates.stored(load);
        try {
            await marks.restore(load);
            if (load.isStale()) return;
            await duplicates.restore(load);
            if (load.isStale()) return;
            // Not waited for: whoever opened the folder needs its list, not its thumbnails.
            void folder.finish(load)
                .then(async () => { if (await missingDates && !load.isStale()) await dates.read(load); })
                .catch((e: unknown) => folder.fail(load, e));
        } catch (e) {
            folder.fail(load, e);
        }
    };

    const chooseFolder = async () => {
        newChoice();
        try {
            const dir = await SelectDirectory();
            if (dir) void openFolder(dir);
        } catch (e) {
            console.error('[folder] failed to choose a folder:', e);
        }
    };

    // The open folder may be among the imports that got a new place.
    const followMoves = (moves: app.ImportsFolderMove[]) => {
        const move = moves.find(m => folder.dir === m.from
            || folder.dir.startsWith(`${m.from}/`) || folder.dir.startsWith(`${m.from}\\`));
        if (move) void openFolder(move.to + folder.dir.slice(move.from.length));
    };

    const showInFileManager = (dir: string) => {
        OpenFolderInFinder(dir).catch(e => console.error('[folder] failed to show the folder:', e));
    };

    const trim = (path: string, start: number, end: number) => {
        folder.update(list => list.map(p => p.Path === path ? withTrim(p, start, end) : p));
        active.update(p => p.Path === path ? withTrim(p, start, end) : p);
    };

    return { folder, marks, active, duplicates, dates, openFolder, chooseFolder, followMoves, showInFileManager, trim };
}

// The models of the bindings are classes, so a changed copy has to be made with createFrom.
function withTrim(photo: model.Photo, start: number, end: number): model.Photo {
    return model.Photo.createFrom({ ...photo, TrimStart: start, TrimEnd: end });
}
