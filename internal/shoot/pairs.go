package shoot

import (
	"cullsnap/internal/raw"
	"path/filepath"
)

// pairShots says which files are one photo: a RAW and the JPEG, or else the
// HEIC, that the camera wrote beside it. It returns the RAW of each shown file
// that has one. With two RAW files or two JPEGs of a name all stay separate:
// there is no telling which belongs to which.
//
// This is the rule of the window (frontend/src/shots.ts), so that an assistant
// counts the same photos as the person. It is narrower than that of
// internal/shots, which keeps every file of a name together when files move.
// testdata/pairs.json holds the cases that both the window and this must pass.
func pairShots(paths []string) map[string]string {
	type files struct{ raws, jpegs, heics []string }
	named := make(map[raw.ShotKey]*files)
	for _, path := range paths {
		key := raw.ShotKeyOf(path)
		f := named[key]
		if f == nil {
			f = &files{}
			named[key] = f
		}
		switch ext := filepath.Ext(path); {
		case raw.IsRAWExt(ext):
			f.raws = append(f.raws, path)
		case raw.IsJPEGExt(ext):
			f.jpegs = append(f.jpegs, path)
		case raw.IsHEICExt(ext):
			f.heics = append(f.heics, path)
		}
	}
	raws := make(map[string]string)
	for _, f := range named {
		shown := f.jpegs
		if len(shown) == 0 {
			shown = f.heics
		}
		if len(f.raws) == 1 && len(shown) == 1 {
			raws[shown[0]] = f.raws[0]
		}
	}
	return raws
}

// marks are the marks of one file.
type marks struct {
	Picked   bool `json:"picked"`
	Rejected bool `json:"rejected"`
	Exported bool `json:"exported"`
	Stars    int  `json:"stars"`
}

// pairMarks is what a photo of two files carries. Older marks of the two can
// differ: then it is picked or exported if one is, rejected only if both are,
// and has the higher stars, as in the window.
func pairMarks(shown, partner marks) marks {
	return marks{
		Picked:   shown.Picked || partner.Picked,
		Rejected: shown.Rejected && partner.Rejected,
		Exported: shown.Exported || partner.Exported,
		Stars:    max(shown.Stars, partner.Stars),
	}
}
