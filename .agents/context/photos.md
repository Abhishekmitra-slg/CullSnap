# Photos on disk

What CullSnap knows about a person's files, and the rules that keep them safe. [The map of the Go code](code-map.md) says what each package does.

## Shots

- **A shot** is everything that belongs to one press of the button: RAW, JPEG or HEIC, `.xmp` files and a Live Photo's video. Ask `internal/shots` before you move or copy a photo, and take all its files along.
- **RAW and JPEG shown as one photo** is only how photos are shown. The database keeps marks per file, so write a mark of a shown photo to both files. The rules are in `frontend/src/shots.ts` for the window and in `internal/shoot` for callers without one. Both are tested with `internal/shoot/testdata/pairs.json`: add a case there.

## Moving

- Whatever moves or copies shots takes `App.locks.Files` (`internal/photofiles`), asks `DriveStalled` and calls `WriteWaiting` first.
- Duplicates and rejects go into `filemove.DuplicatesFolder` and `filemove.RejectsFolder` beside the photos. Walks that list photos skip both (`filemove.IsOwnFolder`). Each kind of move is undone on its own.
- Flags and ratings of moved photos stay at the original path. `MovePhotoData` follows a new name.
- `internal/moves` knows no AI: the search for similar shots gets `KeeperScores` handed in.

## Groups of similar shots

- The search stores them, and every read compares them with the disk (`internal/moves/similar.go`).
- `MoveDuplicates` takes only unchanged photos of a stored group, with all their files, and leaves at least one photo of every group.
- The person's picks and stars count before the search's suggestion, on every read (`preferMarked`).
- Hashes and quality come from the cached 300 pixel thumbnails, not from the originals, because those may be on a slow USB drive. Where there is an AI score, it counts for 40 percent of the quality.

## Star ratings and .xmp files

- `internal/ratings` writes the database first. Then one worker makes file and database agree, by what the file last said (the table `rating_sidecars`).
- `internal/xmp` changes only the bytes of the rating. What it does not understand, it refuses.

## Imports

- The imports folder holds originals, possibly the only copies. Nothing may delete or replace a file there, except for an `.xmp` file whose rating changes.
- Imports of older versions were in the cache and are moved once. A source file is deleted only right after a comparison byte for byte, and the journal is in `import_moves`.

## Reading

- HEIC is converted once for equal requests at the same time.
- The large view loads a picture by its address in `<img>`. It draws the sharpest picture that is already decoded, and the original only for 100%.
- A score stores the size and exact date of its file. Any difference analyzes the photo again and drops its description.
- `GetRecentShoots` never touches a recent folder, because its drive can hang. What a card shows is recorded when the folder is scanned (`recent_shoots`).
