package app

import (
	"context"
	"cullsnap/internal/filemove"
	"cullsnap/internal/jobs"
	"cullsnap/internal/logger"
	"cullsnap/internal/ratings"
	"cullsnap/internal/raw"
	"cullsnap/internal/scanner"
	"cullsnap/internal/shots"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// SetPhotoFlags marks photos as picked ("pick"), rejected ("reject") or neither
// ("none"), all of them or none. It takes a list so that marking many photos is
// one step. sessionID is the opened folder, as for ToggleSelection.
func (a *App) SetPhotoFlags(paths []string, sessionID, flag string) (err error) {
	_, end, err := a.begin("flagging photos")
	if err != nil {
		return err
	}
	defer end(&err)
	logger.Log.Debug("app: flagging photos", "photos", len(paths), "flag", flag)
	by, err := a.store.Person()
	if err != nil {
		return err
	}
	if err := a.store.SetFlags(by, paths, sessionID, storage.Flag(flag)); err != nil {
		return fmt.Errorf("failed to flag %d photos: %w", len(paths), err)
	}
	return nil
}

// GetRejected returns the rejected photos below a folder.
func (a *App) GetRejected(dirPath string) (_ []string, err error) {
	_, end, err := a.begin("listing rejected photos")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	paths, err := a.store.GetRejectedInDirectory(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to list rejected photos of %s: %w", dirPath, err)
	}
	return paths, nil
}

// GetRejectUndoCount returns how many files UndoRejectMove would put back. Unlike
// PlanRejects it reads no disk and leaves the last plan valid, so the window can
// ask after every move and undo.
func (a *App) GetRejectUndoCount(dirPath string) (_ int, err error) {
	_, end, err := a.begin("counting moved rejects")
	if err != nil {
		return 0, err
	}
	defer end(&err)
	moves, err := a.store.GetLastMoves(storage.MoveReject, filepath.Clean(dirPath))
	if err != nil {
		return 0, fmt.Errorf("failed to check for undoable moves in %s: %w", dirPath, err)
	}
	return len(moves), nil
}

// RejectShot is what moves for one rejected photo.
type RejectShot struct {
	Photo string   `json:"photo"` // the photo file that stands for the shot
	Files []string `json:"files"` // every file that moves, the photo among them
}

// RejectPlan is what MoveRejects would do, for the user to confirm.
type RejectPlan struct {
	ID           string       `json:"id"`
	Shots        []RejectShot `json:"shots"`
	Files        int          `json:"files"`
	Bytes        int64        `json:"bytes"`
	PartnersStay int          `json:"partnersStay"` // photos whose RAW or JPEG partner stays
	NotFound     []string     `json:"notFound"`     // rejected, but not on disk
	UndoCount    int          `json:"undoCount"`    // files that UndoRejectMove would restore
}

// MoveRejectsResult reports what a move did, including a partial one.
type MoveRejectsResult struct {
	Moved     []MovedDuplicate `json:"moved"`
	Skipped   []string         `json:"skipped"` // no longer as planned, so nothing of them moved
	Errors    []string         `json:"errors"`
	Cancelled bool             `json:"cancelled"`
}

// keptPlans is how many plans can still be confirmed. A plan of a drive that stopped
// answering never ends, so the window cannot wait for one plan before it asks for
// the next, and the one that ends last is not always the one it shows.
const keptPlans = 4

// rejectsPlanIDs numbers the plans. The clock would not do: two plans can end in the
// same tick, and MoveRejects takes the first plan with the ID it is given.
var rejectsPlanIDs atomic.Uint64

// rejectsPlan is one plan. MoveRejects accepts only what a plan lists, because
// Wails exposes it to the whole frontend.
type rejectsPlan struct {
	id           string
	dir          string
	withPartners bool
	leave        []string // rejected files that are not to move
	shots        []plannedShot
}

type plannedShot struct {
	photos   []string // the photo files that move; they identify the shot
	rejected []string // those of photos that the user rejected, which have to stay so
	files    []string // every file that moves
}

// key tells whether two plans mean the same photos.
func (s *plannedShot) key() string {
	return strings.Join(s.photos, "\x00") + "\x01" + strings.Join(s.rejected, "\x00")
}

// rejectsFound is what the folder of a plan holds at one moment.
type rejectsFound struct {
	shots        []plannedShot
	partnersStay int
	notFound     []string
}

// PlanRejects lists what moving the rejected photos below dirPath would do. With
// withPartners the RAW or JPEG partner of a rejected photo moves too, unless it
// is picked. The rejected files in leave stay: the window shows a RAW and its JPEG
// as one photo, which is not rejected while only one of the two is.
func (a *App) PlanRejects(dirPath string, withPartners bool, leave []string) (_ *RejectPlan, err error) {
	ctx, end, err := a.begin("planning the move of rejects")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.planRejects(ctx, dirPath, withPartners, leave)
}

func (a *App) planRejects(ctx context.Context, dirPath string, withPartners bool, leave []string) (*RejectPlan, error) {
	dir := filepath.Clean(dirPath)
	found, err := a.findRejects(ctx, dir, withPartners, leave)
	if err != nil {
		return nil, err
	}
	undoable, err := a.store.GetLastMoves(storage.MoveReject, dir)
	if err != nil {
		return nil, fmt.Errorf("failed to check for undoable moves: %w", err)
	}

	plan := &RejectPlan{
		ID:           strconv.FormatUint(rejectsPlanIDs.Add(1), 36),
		Shots:        make([]RejectShot, 0, len(found.shots)),
		PartnersStay: found.partnersStay,
		NotFound:     append([]string{}, found.notFound...),
		UndoCount:    len(undoable),
	}
	for _, shot := range found.shots {
		plan.Shots = append(plan.Shots, RejectShot{Photo: shot.photos[0], Files: shot.files})
		plan.Files += len(shot.files)
		for _, file := range shot.files {
			// A file that is gone by now only makes the size too small.
			if info, err := os.Lstat(file); err == nil {
				plan.Bytes += info.Size()
			}
		}
	}

	a.rejectsMu.Lock()
	defer a.rejectsMu.Unlock()
	a.rejectsPlans = append(a.rejectsPlans, rejectsPlan{id: plan.ID, dir: dir, withPartners: withPartners, leave: leave, shots: found.shots})
	if extra := len(a.rejectsPlans) - keptPlans; extra > 0 {
		a.rejectsPlans = slices.Delete(a.rejectsPlans, 0, extra)
	}
	logger.Log.Debug("rejects: planned", "path", dir, "shots", len(plan.Shots), "files", plan.Files, "notFound", len(plan.NotFound))
	return plan, nil
}

// findRejects matches the rejected photos below dir with what is on disk.
func (a *App) findRejects(ctx context.Context, dir string, withPartners bool, leave []string) (*rejectsFound, error) {
	rejected, err := a.store.GetRejectedInDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to list rejected photos: %w", err)
	}
	rejected = slices.DeleteFunc(rejected, func(path string) bool { return slices.Contains(leave, path) })
	// A rejected photo that was moved already keeps its flag, so that an undo
	// brings it back. It is not missing.
	movedBefore, err := a.store.MovedFrom(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to list moved rejects: %w", err)
	}

	byFolder := make(map[string][]string)
	var folders []string
	for _, path := range rejected {
		if !listedBelow(dir, path) {
			continue
		}
		folder := filepath.Dir(path)
		if byFolder[folder] == nil {
			folders = append(folders, folder)
		}
		byFolder[folder] = append(byFolder[folder], path)
	}

	found := &rejectsFound{}
	for _, folder := range folders {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("failed to plan the move of rejects: %w", err)
		}
		if err := a.findRejectsIn(ctx, folder, byFolder[folder], movedBefore, withPartners, leave, found); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// listedBelow reports whether the grid of dir shows the file at path, and whether
// it is one that can be moved aside.
func listedBelow(dir, path string) bool {
	if !scanner.IsSupportedExt(filepath.Ext(path)) {
		return false
	}
	relative, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	parts := strings.Split(relative, string(filepath.Separator))
	for _, folder := range parts[:len(parts)-1] {
		if strings.HasPrefix(folder, ".") || filemove.IsOwnFolder(folder) {
			return false
		}
	}
	// The opened folder can itself be the rejects folder, where nothing is left to do.
	return !strings.HasPrefix(parts[len(parts)-1], ".") &&
		!filemove.IsFolder(filepath.Base(filepath.Dir(path)), filemove.RejectsFolder)
}

// findRejectsIn adds the rejected photos of one folder to found.
func (a *App) findRejectsIn(ctx context.Context, folder string, rejected []string, movedBefore map[string][]storage.DuplicateMove, withPartners bool, leave []string, found *rejectsFound) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		// Most likely the drive is unplugged. Nothing of this folder moves.
		logger.Log.Warn("rejects: folder cannot be read", "path", folder, "error", err)
	}
	var images, sidecars, others []string
	present := make(map[string]bool, len(entries))
	imageExts := raw.ImageExtensions()
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(folder, entry.Name())
		present[path] = true
		switch {
		case imageExts[strings.ToLower(filepath.Ext(path))]:
			images = append(images, path)
		case raw.IsSidecar(path):
			sidecars = append(sidecars, path)
		default:
			others = append(others, path)
		}
	}
	isRejected := make(map[string]bool, len(rejected))
	for _, path := range rejected {
		if present[path] {
			newcomer, err := a.tookPlaceOfReject(path, movedBefore[path])
			if err != nil {
				return err
			}
			// The flag is the moved photo's, not this file's.
			isRejected[path] = !newcomer
		} else if movedBefore[path] == nil {
			found.notFound = append(found.notFound, path)
		}
	}
	if !slices.ContainsFunc(rejected, func(path string) bool { return isRejected[path] }) {
		return nil
	}

	flags, err := a.store.FlagsOf(append(slices.Clone(images), others...))
	if err != nil {
		return fmt.Errorf("failed to read the flags of %s: %w", folder, err)
	}
	grouped, err := shots.Group(ctx, images, sidecars, others)
	if err != nil {
		return fmt.Errorf("failed to group the files of %s: %w", folder, err)
	}

	moving := make(map[string]bool)
	for _, shot := range grouped {
		var photos []string
		partnerStays := false
		all := shot.PhotoFiles()
		anyRejected := slices.ContainsFunc(all, func(file string) bool { return isRejected[file] })
		if !anyRejected {
			continue
		}
		held := heldPair(all, leave)
		for _, file := range all {
			if isRejected[file] || withPartners && flags[file] != storage.FlagPick && !held[file] {
				photos = append(photos, file)
			} else {
				partnerStays = true
			}
		}
		files := shot.Moving(photos)
		// A picked video stays, with the edits named after it.
		for _, video := range shot.LiveVideos {
			if flags[video] != storage.FlagPick {
				continue
			}
			stays := append(shots.EditsOf(video, sidecars, shot.LiveVideos), video)
			files = slices.DeleteFunc(files, func(file string) bool { return slices.Contains(stays, file) })
		}
		for _, file := range files {
			moving[file] = true
		}
		if partnerStays {
			found.partnersStay++
		}
		chosen := slices.DeleteFunc(slices.Clone(photos), func(file string) bool { return !isRejected[file] })
		found.shots = append(found.shots, plannedShot{photos: photos, rejected: chosen, files: files})
	}

	// Videos that were rejected themselves and do not move with a photo.
	named := make(map[raw.ShotKey]int)
	for _, path := range slices.Concat(images, others) {
		named[raw.ShotKeyOf(path)]++
	}
	for _, video := range others {
		if isRejected[video] && !moving[video] {
			files := append([]string{video}, shots.EditsOf(video, sidecars, others)...)
			// clip.xmp is the video's if no other file is called clip.
			if named[raw.ShotKeyOf(video)] == 1 {
				for _, sidecar := range sidecars {
					_, ext := raw.SplitShotPath(sidecar)
					if strings.EqualFold(ext, raw.SidecarExt) && raw.ShotKeyOf(sidecar) == raw.ShotKeyOf(video) {
						files = append(files, sidecar)
					}
				}
			}
			found.shots = append(found.shots, plannedShot{photos: []string{video}, rejected: []string{video}, files: files})
		}
	}
	return nil
}

// heldPair returns the files of a shot that stay even when partners move: those in
// leave and the RAW and still photos paired with them. The window shows such a pair
// as one photo that is not rejected, so a rejected third file of the same name,
// such as a HEIC beside a RAW and its JPEG, must not take it along. Which still
// photo a RAW is paired with follows the window (frontend/src/shots.ts).
func heldPair(files, leave []string) map[string]bool {
	left := func(file string) bool { return slices.Contains(leave, file) }
	if !slices.ContainsFunc(files, left) {
		return nil
	}
	hasJPEG := slices.ContainsFunc(files, func(file string) bool { return raw.IsJPEGExt(filepath.Ext(file)) })
	held := make(map[string]bool, len(files))
	for _, file := range files {
		ext := filepath.Ext(file)
		paired := raw.IsRAWExt(ext) || raw.IsJPEGExt(ext) || raw.IsHEICExt(ext) && !hasJPEG
		held[file] = paired || left(file)
	}
	return held
}

// tookPlaceOfReject reports whether the file at path is another one than the
// rejected photo that was moved from there: the person has not rejected this one
// since the move, and it has another size, or the moved one is still where it went.
// The moves of Find Duplicates count too, because the flag stays behind then as well.
func (a *App) tookPlaceOfReject(path string, moves []storage.DuplicateMove) (bool, error) {
	if len(moves) == 0 {
		return false, nil
	}
	rejectedAt, err := a.store.RejectedAt(path)
	if err != nil {
		return false, fmt.Errorf("failed to check the flag of %s: %w", path, err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false, fmt.Errorf("failed to inspect %s: %w", path, err)
	}
	for _, m := range moves {
		if rejectedAt.After(time.Unix(0, m.BatchID)) {
			continue
		}
		if info.Size() != m.Size {
			return true, nil
		}
		// Gone, or only a placeholder: put back by hand, or never moved.
		if _, err := os.Lstat(m.MovedPath); err == nil && !filemove.IsReservation(m.MovedPath, path) {
			return true, nil
		}
	}
	return false, nil
}

func (a *App) emitRejectsProgress(current, total int, message string) {
	a.emit("rejects-progress", map[string]interface{}{
		"current": current,
		"total":   total,
		"message": message,
	})
}

// startRejectsJob lists a move or undo of rejects as a job, as startDedupeJob does
// for duplicates.
func (a *App) startRejectsJob(parent context.Context, kind, dir string) (context.Context, func(current, total int, message string), *jobs.Handle) {
	ctx, cancel := context.WithCancel(parent)
	job := a.jobs.Start(kind, filepath.Clean(dir), unitPhotos, cancel)
	return ctx, func(current, total int, message string) {
		job.Progress(int64(current), int64(total), message)
		a.emitRejectsProgress(current, total, message)
	}, job
}

// MoveRejects moves the photos of a plan into the "CullSnap Rejects" subfolder of
// their folder. Nothing is deleted, and UndoRejectMove brings them back.
func (a *App) MoveRejects(dirPath, planID string) (_ *MoveRejectsResult, err error) {
	appCtx, end, err := a.begin("move of rejects")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	ctx, finish, err := a.locks.StartRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := a.startRejectsJob(ctx, jobRejects, dirPath)
	defer job.Finish(ctx, &err)
	res, err := a.moveRejects(ctx, dirPath, planID, progress)
	if res != nil && len(res.Errors) > 0 {
		reportFailures(ctx, job, len(res.Moved), "Some rejected photos could not be moved. Details are in the log.")
	}
	return res, err
}

func (a *App) moveRejects(ctx context.Context, dirPath, planID string, progress func(current, total int, message string)) (*MoveRejectsResult, error) {
	dir := filepath.Clean(dirPath)

	a.rejectsMu.Lock()
	found := slices.IndexFunc(a.rejectsPlans, func(p rejectsPlan) bool { return p.id == planID && p.dir == dir })
	var plan rejectsPlan
	accepted := found >= 0
	if accepted {
		plan = a.rejectsPlans[found]
		a.rejectsPlans = nil // one confirmation uses up every plan
	}
	a.rejectsMu.Unlock()
	if !accepted {
		return nil, errors.New("the list of rejects is out of date, check it again")
	}

	// So that no export or edit file changes a shot halfway through the move.
	if err := a.locks.Files.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("stopped while waiting for the files: %w", err)
	}
	defer a.locks.Files.Unlock()
	// The edit files move with their photos, so they must hold the latest stars.
	a.ratings.WriteWaiting(ctx)
	if a.ratings.DriveStalled(dirPath) {
		return nil, ratings.ErrDriveNotAnswering
	}

	// Files can have changed since the plan was shown. An edit file that is new
	// since then moves along, but no other photo than the user confirmed.
	current, err := a.findRejects(ctx, dir, plan.withPartners, plan.leave)
	if err != nil {
		return nil, err
	}
	now := make(map[string]plannedShot, len(current.shots))
	for _, shot := range current.shots {
		now[shot.key()] = shot
	}

	logger.Log.Info("rejects: moving", "path", dir, "shots", len(plan.shots))
	var planned []string
	for _, shot := range plan.shots {
		planned = append(planned, shot.files...)
	}
	sweepTemporaryCopies(planned, filemove.RejectsFolder)

	journal := &moveJournal{store: a.store, kind: storage.MoveReject, batchID: time.Now().UnixNano(), dir: dir}
	res := &MoveRejectsResult{Moved: []MovedDuplicate{}, Skipped: []string{}, Errors: []string{}}
	for i, shot := range plan.shots {
		if ctx.Err() != nil {
			res.Cancelled = true
			break
		}
		a.moveRejectedShot(shot, now, journal, res)
		progress(i+1, len(plan.shots), "Moving rejected photos...")
	}
	return res, nil
}

// moveRejectedShot moves one shot of the plan, if it is still as planned.
func (a *App) moveRejectedShot(planned plannedShot, now map[string]plannedShot, journal filemove.Journal, res *MoveRejectsResult) {
	shot, ok := now[planned.key()]
	if ok {
		// Right before the move, so that a key pressed during a long run counts.
		flags, err := a.store.FlagsOf(shot.files)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("failed to move %s: %v", planned.photos[0], err))
			return
		}
		stillRejected := !slices.ContainsFunc(shot.rejected, func(file string) bool { return flags[file] != storage.FlagReject })
		picked := slices.ContainsFunc(shot.files, func(file string) bool { return flags[file] == storage.FlagPick })
		ok = stillRejected && !picked
	}
	if !ok {
		logger.Log.Info("rejects: photo changed since the plan, left where it is", "path", planned.photos[0])
		res.Skipped = append(res.Skipped, planned.photos[0])
		return
	}
	moves, err := filemove.Together(shot.files, filemove.RejectsFolder, journal)
	for _, m := range moves {
		res.Moved = append(res.Moved, MovedDuplicate{OriginalPath: m.OriginalPath, MovedPath: m.MovedPath})
	}
	if err != nil {
		logger.Log.Error("rejects: move failed", "path", planned.photos[0], "error", err)
		res.Errors = append(res.Errors, fmt.Sprintf("failed to move %s: %v", strings.Join(shot.files, " and "), err))
	}
}

// UndoRejectMove puts the most recently moved rejects of dirPath back where they
// came from. It works after a restart.
func (a *App) UndoRejectMove(dirPath string) (_ *UndoDuplicatesResult, err error) {
	appCtx, end, err := a.begin("undo of a move of rejects")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	ctx, finish, err := a.locks.StartRun(appCtx)
	if err != nil {
		return nil, err
	}
	defer finish()
	ctx, progress, job := a.startRejectsJob(ctx, jobRejectsUndo, dirPath)
	defer job.Finish(ctx, &err)
	if err := a.locks.Files.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("stopped while waiting for the files: %w", err)
	}
	defer a.locks.Files.Unlock()
	a.ratings.WriteWaiting(ctx)
	if a.ratings.DriveStalled(dirPath) {
		return nil, ratings.ErrDriveNotAnswering
	}
	res, err := a.undoMoves(ctx, storage.MoveReject, dirPath, progress)
	if res != nil && len(res.Errors) > 0 {
		reportFailures(ctx, job, res.Restored, "Some photos could not be restored. Details are in the log.")
	}
	return res, err
}

// CancelRejects stops a move or an undo of rejects after the current photo.
func (a *App) CancelRejects() {
	a.CancelDeduplicate()
}
