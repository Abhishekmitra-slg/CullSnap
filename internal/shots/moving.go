package shots

import (
	"cullsnap/internal/raw"
	"path/filepath"
	"slices"
	"strings"
)

// Moving returns the files that move when, of the shot's photo files, only the
// given ones do. With all of them that is every file of the shot.
//
// An edit file named after one file, such as IMG_1.CR3.xmp, goes with that file.
// IMG_1.xmp goes with the RAW, and stays unless every RAW of the shot moves. A
// Live Photo's video goes with its still, so it stays while one of those does.
func (s *Shot) Moving(photos []string) []string {
	moving := make(map[string]bool, len(photos))
	for _, file := range photos {
		moving[file] = true
	}
	all := s.PhotoFiles()
	var moved []string
	stills, movedStills, raws, movedRAWs := 0, 0, 0, 0
	for _, file := range all {
		isRAW := raw.IsRAWExt(filepath.Ext(file))
		if isRAW {
			raws++
		} else {
			stills++
		}
		if !moving[file] {
			continue
		}
		moved = append(moved, file)
		if isRAW {
			movedRAWs++
		} else {
			movedStills++
		}
	}
	switch len(moved) {
	case 0:
		return nil
	case len(all):
		return s.Files()
	}
	withVideo := stills > 0 && movedStills == stills
	if withVideo {
		moved = append(moved, s.LiveVideos...)
	}
	for _, sidecar := range s.Sidecars {
		named := strings.TrimSuffix(sidecar, filepath.Ext(sidecar))
		switch {
		case namedAfter(named, s.LiveVideos) != "":
			if withVideo {
				moved = append(moved, sidecar)
			}
		case namedAfter(named, all) != "":
			if moving[namedAfter(named, all)] {
				moved = append(moved, sidecar)
			}
		case raws > 0 && movedRAWs == raws:
			moved = append(moved, sidecar)
		}
	}
	return moved
}

// EditsOf returns the edit files named after one file, such as IMG_1.MOV.xmp.
// files are the other files with such names, which tell apart names that differ
// only in case.
func EditsOf(file string, sidecars, files []string) []string {
	var edits []string
	for _, sidecar := range sidecars {
		if namedAfter(strings.TrimSuffix(sidecar, filepath.Ext(sidecar)), files) == file {
			edits = append(edits, sidecar)
		}
	}
	return edits
}

// namedAfter returns the file that name refers to: the exact one, or else the only
// one that differs in case, since tools mix cases. It returns "" for none.
func namedAfter(name string, files []string) string {
	if slices.Contains(files, name) {
		return name
	}
	found := ""
	for _, file := range files {
		if strings.EqualFold(file, name) {
			if found != "" {
				return ""
			}
			found = file
		}
	}
	return found
}
