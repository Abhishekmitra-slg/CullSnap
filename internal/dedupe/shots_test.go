package dedupe

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGroupShots(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		want  [][]string
	}{
		{"pair", []string{"d/IMG_1.CR3", "d/IMG_1.JPG"}, [][]string{{"d/IMG_1.JPG", "d/IMG_1.CR3"}}},
		{"names differ in case", []string{"d/IMG_1.nef", "d/img_1.jpeg"}, [][]string{{"d/img_1.jpeg", "d/IMG_1.nef"}}},
		{"two RAW formats with a JPEG", []string{"d/a.cr2", "d/a.dng", "d/a.jpg"}, [][]string{{"d/a.jpg", "d/a.cr2", "d/a.dng"}}},
		{"other folder", []string{"d/a.cr2", "e/a.jpg"}, [][]string{{"d/a.cr2"}, {"e/a.jpg"}}},
		{"other name", []string{"d/a.cr2", "d/a_1.jpg"}, [][]string{{"d/a.cr2"}, {"d/a_1.jpg"}}},
		{"RAW formats without a JPEG", []string{"d/a.cr2", "d/a.dng"}, [][]string{{"d/a.cr2"}, {"d/a.dng"}}},
		{"JPEG names without a RAW", []string{"d/a.jpeg", "d/a.jpg"}, [][]string{{"d/a.jpeg"}, {"d/a.jpg"}}},
		{"PNG is not part of a pair", []string{"d/a.cr2", "d/a.jpg", "d/a.png"}, [][]string{{"d/a.jpg", "d/a.cr2"}, {"d/a.png"}}},
		{"HEIC of a RAW", []string{"d/IMG_1.DNG", "d/IMG_1.HEIC"}, [][]string{{"d/IMG_1.HEIC", "d/IMG_1.DNG"}}},
		{"HEIC and JPEG of a RAW", []string{"d/a.cr2", "d/a.heif", "d/a.jpg"}, [][]string{{"d/a.jpg", "d/a.heif", "d/a.cr2"}}},
		{"HEIC and JPEG without a RAW", []string{"d/a.heic", "d/a.jpg"}, [][]string{{"d/a.heic"}, {"d/a.jpg"}}},
		{"no files", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got [][]string
			for _, p := range groupShots(tt.paths) {
				got = append(got, p.Files())
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// writePair creates a throwaway JPEG and RAW and returns their paths.
func writePair(t *testing.T, dir string) []string {
	t.Helper()
	files := []string{filepath.Join(dir, "IMG_1.jpg"), filepath.Join(dir, "IMG_1.cr3")}
	for _, path := range files {
		writeFile(t, path, "original "+filepath.Ext(path))
	}
	return files
}

func TestMoveDuplicate_PairGetsTheSameNumber(t *testing.T) {
	// Only one of the two names is taken. Numbering just that file would split the pair.
	for _, taken := range []string{"IMG_1.jpg", "IMG_1.cr3"} {
		t.Run(taken, func(t *testing.T) {
			dir := t.TempDir()
			files := writePair(t, dir)
			writeFile(t, filepath.Join(dir, "duplicates", taken), "old")

			moves, err := MoveDuplicate(files, nil)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{"IMG_1_1.jpg", "IMG_1_1.cr3"} {
				if filepath.Base(moves[i].MovedPath) != want {
					t.Errorf("moved to %s, want %s", moves[i].MovedPath, want)
				}
				assertContent(t, moves[i].MovedPath, "original "+filepath.Ext(want))
			}
			assertContent(t, filepath.Join(dir, "duplicates", taken), "old")
			if got := listFiles(t, dir); len(got) != 3 {
				t.Errorf("unexpected files: %v", got)
			}
		})
	}
}

func TestRestoreDuplicate_PairGetsTheSameNumber(t *testing.T) {
	dir := t.TempDir()
	files := writePair(t, dir)
	moves, err := MoveDuplicate(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, files[1], "newer")

	restored, err := RestoreDuplicate(moves, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, files[1], "newer")
	assertContent(t, filepath.Join(dir, "IMG_1_1.jpg"), "original .jpg")
	assertContent(t, filepath.Join(dir, "IMG_1_1.cr3"), "original .cr3")
	if len(restored) != 2 || len(listFiles(t, dir)) != 3 {
		t.Errorf("restored=%v files=%v", restored, listFiles(t, dir))
	}
}

// failRenameOf makes renaming (and the copy fallback) fail for one file name.
func failRenameOf(t *testing.T, ext string, times int) {
	t.Helper()
	fails := func(path string) bool {
		if times > 0 && strings.HasSuffix(path, ext) {
			times--
			return true
		}
		return false
	}
	renameFile = func(src, dst string) error {
		if strings.HasSuffix(src, ext) && times > 0 {
			return errors.New("rename failed")
		}
		return os.Rename(src, dst)
	}
	removeSource = func(path string) error {
		if fails(path) {
			return errors.New("permission denied")
		}
		return os.Remove(path)
	}
	t.Cleanup(func() { renameFile, removeSource = os.Rename, os.Remove })
}

func TestMoveDuplicate_PairMovesTogetherOrNotAtAll(t *testing.T) {
	for _, failing := range []string{".jpg", ".cr3"} {
		t.Run(failing, func(t *testing.T) {
			failRenameOf(t, failing, 1)
			dir := t.TempDir()
			files := writePair(t, dir)
			journal := &fakeJournal{records: map[int64]string{}}

			moves, errs := MoveDuplicates(context.Background(), [][]string{files}, journal, nil)
			if len(moves) != 0 || len(errs) != 1 {
				t.Fatalf("moves=%v errs=%v", moves, errs)
			}
			assertContent(t, files[0], "original .jpg")
			assertContent(t, files[1], "original .cr3")
			if len(listFiles(t, dir)) != 2 || len(journal.records) != 0 {
				t.Errorf("files=%v records=%v", listFiles(t, dir), journal.records)
			}
		})
	}
}

func TestRestoreDuplicate_PairMovesTogetherOrNotAtAll(t *testing.T) {
	dir := t.TempDir()
	moves, err := MoveDuplicate(writePair(t, dir), nil)
	if err != nil {
		t.Fatal(err)
	}
	failRenameOf(t, ".cr3", 1)
	restored, err := RestoreDuplicate(moves, nil)
	if err == nil || len(restored) != 0 {
		t.Fatalf("restored=%v err=%v", restored, err)
	}
	for _, move := range moves {
		assertContent(t, move.MovedPath, "original "+filepath.Ext(move.MovedPath))
	}
	if len(listFiles(t, dir)) != 2 {
		t.Errorf("unexpected files: %v", listFiles(t, dir))
	}
}

// If the second file fails and the first cannot go back either, the first file
// must be reported and stay recorded, so that the user can still undo it.
func TestMoveDuplicate_ReportsFileThatCannotGoBack(t *testing.T) {
	dir := t.TempDir()
	files := writePair(t, dir)
	inDuplicates := func(path string) bool { return IsDuplicatesDir(filepath.Base(filepath.Dir(path))) }
	blocked := func(path string) bool { return strings.HasSuffix(path, ".cr3") || inDuplicates(path) }
	renameFile = func(src, dst string) error {
		if blocked(src) {
			return errors.New("rename failed")
		}
		return os.Rename(src, dst)
	}
	removeSource = func(path string) error {
		if blocked(path) {
			return errors.New("permission denied")
		}
		return os.Remove(path)
	}
	t.Cleanup(func() { renameFile, removeSource = os.Rename, os.Remove })
	journal := &fakeJournal{records: map[int64]string{}}

	moves, err := MoveDuplicate(files, journal)
	if err == nil {
		t.Fatal("expected an error")
	}
	if len(moves) != 1 || moves[0].OriginalPath != files[0] || len(journal.records) != 1 {
		t.Fatalf("moves=%v records=%v", moves, journal.records)
	}
	assertContent(t, moves[0].MovedPath, "original .jpg")
	assertContent(t, files[1], "original .cr3")
	if len(listFiles(t, dir)) != 2 {
		t.Errorf("unexpected files: %v", listFiles(t, dir))
	}
}

func TestAttachSidecars(t *testing.T) {
	tests := []struct {
		name       string
		photos     []string
		sidecars   []string
		otherFiles []string
		want       map[string][]string // photo path to its edit files
	}{
		{
			name: "Adobe name with a pair", photos: []string{"d/a.cr3", "d/a.jpg"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{"d/a.jpg": {"d/a.xmp"}},
		},
		{
			name: "darktable names for both files of a pair", photos: []string{"d/a.CR3", "d/a.jpg"},
			sidecars: []string{"d/a.cr3.xmp", "d/a.jpg.xmp"}, want: map[string][]string{"d/a.jpg": {"d/a.cr3.xmp", "d/a.jpg.xmp"}},
		},
		{
			name: "single JPEG, name differs in case", photos: []string{"d/A.JPG"},
			sidecars: []string{"d/a.XMP"}, want: map[string][]string{"d/A.JPG": {"d/a.XMP"}},
		},
		{
			name: "RAW wins over PNG and video", photos: []string{"d/a.cr3", "d/a.png"}, otherFiles: []string{"d/a.mov"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{"d/a.cr3": {"d/a.xmp"}},
		},
		{
			name: "unclear: JPEG and video", photos: []string{"d/a.jpg"}, otherFiles: []string{"d/a.mov"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "unclear: two separate RAWs", photos: []string{"d/a.cr2", "d/a.dng"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "belongs to a video", otherFiles: []string{"d/a.mov"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "photo of the edit file is gone", photos: []string{"d/a.jpg"},
			sidecars: []string{"d/a.cr3.xmp"}, want: map[string][]string{},
		},
		{
			name: "names differ only in case", photos: []string{"d/A.jpg", "d/a.jpg"},
			sidecars: []string{"d/A.jpg.xmp", "d/a.jpg.xmp"},
			want:     map[string][]string{"d/A.jpg": {"d/A.jpg.xmp"}, "d/a.jpg": {"d/a.jpg.xmp"}},
		},
		{
			name: "unclear: case matches neither photo", photos: []string{"d/IMG.jpg", "d/img.jpg"},
			sidecars: []string{"d/Img.jpg.xmp"}, want: map[string][]string{},
		},
		{
			name: "unclear: JPEG and a type the app does not know", photos: []string{"d/a.jpg"}, otherFiles: []string{"d/a.tif"},
			sidecars: []string{"d/a.xmp"}, want: map[string][]string{},
		},
		{
			name: "other folder", photos: []string{"d/a.jpg"},
			sidecars: []string{"e/a.xmp", "e/a.jpg.xmp"}, want: map[string][]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			photos := groupShots(tt.photos)
			attachSidecars(photos, tt.sidecars, tt.otherFiles)
			got := map[string][]string{}
			for _, p := range photos {
				if len(p.Sidecars) > 0 {
					got[p.Path] = p.Sidecars
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// If any name is taken, edit files must keep matching their photo.
func TestMoveDuplicate_NumbersSidecarsLikeTheirPhoto(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, ext := range []string{".jpg", ".CR3", ".xmp", ".CR3.xmp"} {
		path := filepath.Join(dir, "IMG_1"+ext)
		writeFile(t, path, ext)
		files = append(files, path)
	}
	writeFile(t, filepath.Join(dir, "duplicates", "IMG_1.xmp"), "old")

	moves, err := MoveDuplicate(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, ext := range []string{".jpg", ".CR3", ".xmp", ".CR3.xmp"} {
		want := filepath.Join(dir, "duplicates", "IMG_1_1"+ext)
		if moves[i].MovedPath != want {
			t.Errorf("moved to %s, want %s", moves[i].MovedPath, want)
		}
		assertContent(t, want, ext)
	}
	assertContent(t, filepath.Join(dir, "duplicates", "IMG_1.xmp"), "old")
}

// After a crash, the name can still be reserved. The next attempt must take it over
// instead of numbering the photo, but only if it was reserved for the same file.
func TestReserve_TakesOverOnlyItsOwnLeftover(t *testing.T) {
	dir := t.TempDir()
	files := writePair(t, dir)
	own := filepath.Join(dir, "duplicates", "IMG_1.cr3")
	writeFile(t, own, reservationText(files[1]))
	moves, err := MoveDuplicate(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	if moves[1].MovedPath != own {
		t.Errorf("moved to %s, want %s", moves[1].MovedPath, own)
	}
	assertContent(t, own, "original .cr3")

	other := t.TempDir()
	files = writePair(t, other)
	foreign := filepath.Join(other, "duplicates", "IMG_1.cr3")
	text := reservationText(filepath.Join(other, "elsewhere", "IMG_1.cr3"))
	writeFile(t, foreign, text)
	moves, err = MoveDuplicate(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, foreign, text)
	if filepath.Base(moves[0].MovedPath) != "IMG_1_1.jpg" || filepath.Base(moves[1].MovedPath) != "IMG_1_1.cr3" {
		t.Errorf("unexpected moves: %v", moves)
	}
}

func TestMove_CrashLeavesRecoverableState(t *testing.T) {
	dir := t.TempDir()
	files := writePair(t, dir)
	renames := 0
	// A panic stands in for a killed process: no cleanup may run after it.
	renameFile = func(src, dst string) error {
		renames++
		if renames == 2 {
			panic("crash")
		}
		return os.Rename(src, dst)
	}
	t.Cleanup(func() { renameFile = os.Rename })
	journal := &fakeJournal{records: map[int64]string{}}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected a crash")
			}
		}()
		_, _ = MoveDuplicate(files, journal)
	}()

	if len(journal.records) != 2 {
		t.Errorf("both files must be recorded before the first one moves, got %v", journal.records)
	}
	movedRAW := filepath.Join(dir, "duplicates", "IMG_1.cr3")
	assertContent(t, filepath.Join(dir, "duplicates", "IMG_1.jpg"), "original .jpg")
	assertContent(t, files[1], "original .cr3")
	assertContent(t, movedRAW, "CullSnap reserved this name for "+files[1]+"\n")

	discarded, err := DiscardUnfinished(movedRAW, files[1])
	if err != nil || !discarded {
		t.Errorf("discarded=%v err=%v", discarded, err)
	}
	discarded, err = DiscardUnfinished(files[1], files[0])
	if err != nil || discarded {
		t.Errorf("a photo must never be discarded: discarded=%v err=%v", discarded, err)
	}
	assertContent(t, files[1], "original .cr3")
}

// The caller can only continue an undo after a crash if it knows every name before
// the first file moves.
func TestRestoreDuplicate_RecordsNamesBeforeMoving(t *testing.T) {
	dir := t.TempDir()
	files := writePair(t, dir)
	moves, err := MoveDuplicate(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, files[0], "newer")
	journal := &fakeJournal{records: map[int64]string{}}
	renameFile = func(src, dst string) error {
		if len(journal.records) != 2 {
			t.Errorf("file moved before all names were recorded: %v", journal.records)
		}
		return os.Rename(src, dst)
	}
	t.Cleanup(func() { renameFile = os.Rename })

	restored, err := RestoreDuplicate(moves, journal)
	if err != nil {
		t.Fatal(err)
	}
	recorded := map[string]bool{}
	for _, path := range journal.records {
		recorded[path] = true
	}
	for _, move := range restored {
		if !recorded[move.OriginalPath] {
			t.Errorf("%s was not recorded: %v", move.OriginalPath, journal.records)
		}
	}
}

// failRestoreOfRAW moves a pair, takes one of its names, and makes the undo fail at
// the RAW. moveBack then runs when the JPEG has to return to the duplicates folder.
func failRestoreOfRAW(t *testing.T, moveBack func(src, dst string) error) (moves []Move, journal *fakeJournal, dir string) {
	t.Helper()
	dir = t.TempDir()
	files := writePair(t, dir)
	moves, err := MoveDuplicate(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, files[0], "newer")
	renameFile = func(src, dst string) error {
		switch {
		case filepath.Ext(src) == ".cr3":
			// Without the file, the copy that follows a failed rename fails too.
			return errors.Join(os.Rename(src, src+".away"), errors.New("read error"))
		case filepath.Base(filepath.Dir(dst)) == DuplicatesDirName:
			return moveBack(src, dst)
		default:
			return os.Rename(src, dst)
		}
	}
	t.Cleanup(func() { renameFile = os.Rename })
	return moves, &fakeJournal{records: map[int64]string{}}, dir
}

// The JPEG may already have a numbered name when the RAW fails. Until the JPEG is back,
// the names have to stay recorded, or the next undo gives the RAW another name.
func TestRestoreDuplicate_KeepsNamesUntilRollbackIsDone(t *testing.T) {
	t.Run("crash before the rollback", func(t *testing.T) {
		moves, journal, _ := failRestoreOfRAW(t, func(_, _ string) error { panic("crash") })
		func() {
			defer func() {
				if recover() == nil {
					t.Error("expected a crash")
				}
			}()
			_, _ = RestoreDuplicate(moves, journal)
		}()
		if len(journal.records) != 2 {
			t.Errorf("expected both names to stay recorded, got %v", journal.records)
		}
	})
	t.Run("JPEG cannot go back", func(t *testing.T) {
		removeSource = func(string) error { return errors.New("permission denied") }
		t.Cleanup(func() { removeSource = os.Remove })
		moves, journal, dir := failRestoreOfRAW(t, func(_, _ string) error { return errors.New("read-only") })
		restored, err := RestoreDuplicate(moves, journal)
		if err == nil {
			t.Fatal("expected an error")
		}
		if len(restored) != 1 || restored[0].OriginalPath != filepath.Join(dir, "IMG_1_1.jpg") {
			t.Errorf("unexpected result: %v", restored)
		}
		if len(journal.records) != 2 {
			t.Errorf("expected both names to stay recorded, got %v", journal.records)
		}
	})
	t.Run("rollback works", func(t *testing.T) {
		moves, journal, _ := failRestoreOfRAW(t, os.Rename)
		restored, err := RestoreDuplicate(moves, journal)
		if err == nil || len(restored) != 0 {
			t.Fatalf("restored=%v err=%v", restored, err)
		}
		assertContent(t, moves[0].MovedPath, "original .jpg")
		if len(journal.records) != 0 {
			t.Errorf("expected no names to stay recorded, got %v", journal.records)
		}
	})
}

// The scan has to notice files of unknown types, or it would take their edits away.
func TestFindDuplicates_LeavesEditFileOfUnknownType(t *testing.T) {
	dir := t.TempDir()
	if err := createTestImage(filepath.Join(dir, "a.jpg"), 64, 64, color.RGBA{90, 90, 90, 255}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "a.tif"), "unknown to the app")
	writeFile(t, filepath.Join(dir, "a.xmp"), "edits of the TIFF")
	groups, err := FindDuplicates(context.Background(), dir, 8, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0].Photos) != 1 || len(groups[0].Photos[0].Sidecars) != 0 {
		t.Errorf("unexpected groups: %+v", groups)
	}
}
