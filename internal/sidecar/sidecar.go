// Package sidecar finds, reads, creates and replaces the .xmp file that holds the
// star rating of a photo. It never writes into the photo itself, and it changes a
// file that is there only in the bytes of its rating (see package xmp).
package sidecar

import (
	"bytes"
	"context"
	"cullsnap/internal/filemove"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"cullsnap/internal/scanner"
	"cullsnap/internal/shots"
	"cullsnap/internal/xmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var (
	// ErrChanged means that the file no longer says what the caller last saw, so
	// nothing was written.
	ErrChanged = errors.New("the sidecar was changed by another program")
	// ErrNoPhoto means that the photo is gone, and a sidecar must not be left
	// without one.
	ErrNoPhoto = errors.New("the photo is not there")
	// ErrRefused means that what has the sidecar's name is not a file that may be
	// replaced: a link, a folder, a read-only file, or one of several.
	ErrRefused = errors.New("the sidecar cannot be replaced")
)

// File is the sidecar of a photo as it was last read or written.
type File struct {
	Path    string // where the sidecar is, or where a new one goes
	Exists  bool
	Data    []byte
	Size    int64
	ModTime time.Time
}

// Rating returns the stars that the file holds, and whether it has a rating
// field. No file, no field and the -1 of rejected photos all count as 0 stars.
func (f *File) Rating() (stars int, rated bool, err error) {
	if !f.Exists {
		return 0, false, nil
	}
	stars, rated, err = xmp.Rating(f.Data)
	if err != nil {
		return 0, false, fmt.Errorf("failed to read %s: %w", f.Path, err)
	}
	return max(stars, 0), rated, nil
}

// Folder is one listing of a folder, from which the sidecar of each of its photos
// is found. It is read once, because a folder can hold thousands of photos, so a
// new comparison needs a new Folder. It is not safe for concurrent use.
type Folder struct {
	dir string
	// sidecars maps a lower case name to the names that are spelled like it. Disks
	// that tell case apart can hold several.
	sidecars map[string][]string
	photos   map[string]*shots.Shot // by the path of each photo file
	stems    map[raw.ShotKey]*stem
	spelled  map[string]int // how many files have a name, ignoring case
}

// stem counts the files that share a name without its extension.
type stem struct{ files, raws int }

// List reads the folder at dir.
func List(ctx context.Context, dir string) (*Folder, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to list %s: %w", dir, err)
	}
	f := &Folder{
		dir:      filepath.Clean(dir),
		sidecars: make(map[string][]string),
		photos:   make(map[string]*shots.Shot),
		stems:    make(map[raw.ShotKey]*stem),
		spelled:  make(map[string]int),
	}
	var photos, sidecarPaths, others []string
	extensions := raw.ImageExtensions()
	for _, entry := range entries {
		path := filepath.Join(f.dir, entry.Name())
		if scanner.IsHidden(f.dir, path) {
			continue
		}
		// Whatever has a sidecar's name is listed, also what is not a file: writing
		// has to see it and refuse.
		if raw.IsSidecar(path) {
			if sweepReservation(path) {
				continue
			}
			f.addSidecar(entry.Name())
			sidecarPaths = append(sidecarPaths, path)
			continue
		}
		if entry.IsDir() {
			continue
		}
		f.spelled[strings.ToLower(entry.Name())]++
		key := raw.ShotKeyOf(path)
		if f.stems[key] == nil {
			f.stems[key] = &stem{}
		}
		f.stems[key].files++
		switch ext := filepath.Ext(path); {
		case extensions[strings.ToLower(ext)]:
			photos = append(photos, path)
			if raw.IsRAWExt(ext) {
				f.stems[key].raws++
			}
		default:
			others = append(others, path)
		}
	}

	found, err := shots.Group(ctx, photos, sidecarPaths, others)
	if err != nil {
		return nil, fmt.Errorf("failed to tell which files of %s belong together: %w", dir, err)
	}
	for _, shot := range found {
		for _, file := range shot.PhotoFiles() {
			f.photos[file] = shot
		}
	}
	// A crash can leave an unfinished sidecar. A folder that cannot be written
	// keeps it, which harms nothing.
	if err := filemove.SweepTemporaryCopies(f.dir); err != nil {
		logDebug("sidecar: unfinished files stay", "dir", f.dir, "error", err)
	}
	logDebug("sidecar: listed folder", "dir", f.dir, "photos", len(photos), "sidecars", len(sidecarPaths))
	return f, nil
}

func (f *Folder) addSidecar(name string) {
	key := strings.ToLower(name)
	if !slices.Contains(f.sidecars[key], name) {
		f.sidecars[key] = append(f.sidecars[key], name)
	}
}

// Locate returns where the sidecar of photo is, or where a new one goes, without
// reading it.
func (f *Folder) Locate(photo string) (string, error) {
	return f.path(photo)
}

// Read returns the sidecar of photo. Without one, the result says where a new one
// would go.
func (f *Folder) Read(photo string) (File, error) {
	path, err := f.path(photo)
	if err != nil {
		return File{}, err
	}
	return read(path)
}

// path returns the sidecar that photo uses, or the one to create for it.
//
// A RAW uses IMG_1.xmp, the name of Adobe's programs, else IMG_1.CR3.xmp. Every
// other file uses IMG_1.JPG.xmp, the name of darktable and digiKam, and takes
// IMG_1.xmp only if that file belongs to it.
func (f *Folder) path(photo string) (string, error) {
	if filepath.Dir(photo) != f.dir {
		return "", fmt.Errorf("failed to find the sidecar of %s: it is not in %s", photo, f.dir)
	}
	name := filepath.Base(photo)
	ext := filepath.Ext(name)
	full := name + raw.SidecarExt
	short := strings.TrimSuffix(name, ext) + raw.SidecarExt
	counts := f.stems[raw.ShotKeyOf(photo)]
	if counts == nil {
		return "", fmt.Errorf("failed to find the sidecar of %s: %w", photo, ErrNoPhoto)
	}

	// IMG_1.JPG.xmp also spells IMG_1.jpg, so two photos that differ only in case
	// use it only under their exact name.
	fullFound, err := f.match(full, f.spelled[strings.ToLower(name)] == 1)
	if err != nil {
		return "", err
	}

	if raw.IsRAWExt(ext) {
		if counts.raws == 1 {
			found, err := f.match(short, true)
			if err != nil {
				return "", err
			}
			if found != "" {
				return found, nil
			}
		}
		switch {
		case fullFound != "":
			return fullFound, nil
		case counts.raws == 1:
			return filepath.Join(f.dir, short), nil
		}
		return filepath.Join(f.dir, full), nil
	}

	if fullFound != "" {
		return fullFound, nil
	}
	if f.ownsShortName(photo, counts) {
		found, err := f.match(short, true)
		if err != nil {
			return "", err
		}
		if found != "" {
			return found, nil
		}
	}
	return filepath.Join(f.dir, full), nil
}

// ownsShortName says whether IMG_1.xmp belongs to this file, which is not a RAW.
func (f *Folder) ownsShortName(photo string, counts *stem) bool {
	if counts.raws > 0 {
		return false
	}
	// A video is no shot of its own: it owns the name only if no other file has it.
	shot := f.photos[photo]
	if shot == nil {
		return counts.files == 1
	}
	return slices.ContainsFunc(shot.Sidecars, func(path string) bool {
		_, ext := raw.SplitShotPath(path)
		return strings.EqualFold(ext, raw.SidecarExt)
	})
}

// match returns the path of the sidecar called name, or "" if there is none.
// The exact spelling wins. Another one is taken only if it is the only one and
// anyCase allows it.
func (f *Folder) match(name string, anyCase bool) (string, error) {
	names := f.sidecars[strings.ToLower(name)]
	switch {
	case slices.Contains(names, name):
		return filepath.Join(f.dir, name), nil
	case len(names) == 0 || !anyCase:
		return "", nil
	case len(names) == 1:
		return filepath.Join(f.dir, names[0]), nil
	}
	return "", fmt.Errorf("failed to choose between %s: %w", strings.Join(names, " and "), ErrRefused)
}

// read reads the sidecar at path. A name that is only reserved, as a crash can
// leave it, counts as no file.
func read(path string) (File, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return File{Path: path}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("failed to inspect %s: %w", path, err)
	}
	if !imports.IsFile(path, info.Mode()) {
		return File{}, fmt.Errorf("failed to read %s, which is not a file: %w", path, ErrRefused)
	}
	if isLeftover(path, info) {
		return File{Path: path}, nil
	}
	in, err := os.Open(path)
	if err != nil {
		return File{}, fmt.Errorf("failed to open %s: %w", path, err)
	}
	// One byte more than is accepted, so that xmp refuses a file that is too large.
	data, err := io.ReadAll(io.LimitReader(in, xmp.MaxSize+1))
	if err = errors.Join(err, in.Close()); err != nil {
		return File{}, fmt.Errorf("failed to read %s: %w", path, err)
	}
	return File{Path: path, Exists: true, Data: data, Size: info.Size(), ModTime: info.ModTime()}, nil
}

// Write stores stars as the rating of photo, if its sidecar still says base
// stars, and returns the sidecar as it then is. A sidecar that already says the
// wanted stars is not touched, and none is created to say 0.
//
// The new content is complete on the disk before it takes the file's name. The
// file is compared once more right before that, and it is left as it is if the
// photo has gone or ctx has ended meanwhile: a caller that gave up on a slow disk
// no longer keeps the files from being moved. Another program that saves the
// same sidecar between this comparison and the rename loses that save. The gap is
// far below a millisecond and exists only for the photo being rated.
func (f *Folder) Write(ctx context.Context, photo string, base, stars int) (File, error) {
	if info, err := os.Stat(photo); errors.Is(err, fs.ErrNotExist) || (err == nil && info.IsDir()) {
		return File{}, fmt.Errorf("failed to rate %s: %w", photo, ErrNoPhoto)
	} else if err != nil {
		return File{}, fmt.Errorf("failed to inspect %s: %w", photo, err)
	}
	old, err := f.Read(photo)
	if err != nil {
		return File{}, err
	}
	current, rated, err := old.Rating()
	if err != nil {
		return old, err
	}
	if current != base {
		return old, fmt.Errorf("failed to rate %s: it has %d stars, not %d: %w", photo, current, base, ErrChanged)
	}
	// A rating of -1 counts as 0 stars, so it stays when 0 is wanted.
	if current == stars && (rated || stars == 0) {
		return old, nil
	}

	var data []byte
	if old.Exists {
		data, err = xmp.WithRating(old.Data, stars)
	} else {
		data, err = xmp.New(stars)
	}
	if err != nil {
		return old, fmt.Errorf("failed to prepare %s: %w", old.Path, err)
	}
	saved, err := replace(&old, data, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := os.Stat(photo); errors.Is(err, fs.ErrNotExist) {
			return ErrNoPhoto
		} else if err != nil {
			return fmt.Errorf("failed to inspect %s: %w", photo, err)
		}
		return nil
	})
	if err != nil {
		return old, err
	}
	f.addSidecar(filepath.Base(old.Path))
	logDebug("sidecar: saved rating", "path", old.Path, "stars", stars, "new", !old.Exists)
	return saved, nil
}

// Ages at which what a crash left of a new sidecar is taken for that. An empty
// file can also be one that another program has just created and not yet filled.
const (
	unfinishedAge = time.Minute
	sweepAge      = time.Hour
)

// isLeftover says whether the file holds nothing but what CullSnap puts in a name
// it takes: all of the reservation, or what a crash let reach the disk of it.
func isLeftover(path string, info fs.FileInfo) bool {
	if filemove.IsReservation(path, reservedFor(path)) {
		return true
	}
	return time.Since(info.ModTime()) >= unfinishedAge && filemove.IsPartialReservation(path, reservedFor(path))
}

// sweepReservation removes an old reservation that a crash left, and says whether
// it did. An empty file stays: nothing tells that it is ours, and writing takes
// it over anyway.
func sweepReservation(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || time.Since(info.ModTime()) < sweepAge || !isLeftover(path, info) {
		return false
	}
	if err := removeLeftover(path); err != nil {
		logDebug("sidecar: leftover stays", "path", path, "error", err)
		return false
	}
	logDebug("sidecar: removed leftover", "path", path)
	return true
}

// removeLeftover removes a leftover that may be replaced: an empty file can also
// be one that somebody locked or gave a second name.
func removeLeftover(path string) error {
	if _, err := writable(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("failed to remove the leftover: %w", err)
	}
	return nil
}

// reserve takes the name of a new sidecar, also from what a crash left there.
func reserve(path string) error {
	err := filemove.Reserve(path, reservedFor(path))
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, statErr := os.Lstat(path)
	if statErr != nil || !info.Mode().IsRegular() || !isLeftover(path, info) {
		return err
	}
	if removeErr := removeLeftover(path); removeErr != nil {
		return removeErr
	}
	return filemove.Reserve(path, reservedFor(path))
}

// reservedFor is what the reservation of a new sidecar is marked with: the name
// alone, so that one a crash left is still known after the folder was renamed.
func reservedFor(path string) string {
	return filepath.Base(path)
}

// replace puts data at old.Path, if that still holds what old does. It returns
// what it wrote, with the size and date the file had before it took the name.
// Reading the name again could return what another program saved since, which
// the caller would then take for its own rating.
func replace(old *File, data []byte, stillWanted func() error) (saved File, err error) {
	var info fs.FileInfo
	if old.Exists {
		if info, err = writable(old.Path); err != nil {
			return File{}, err
		}
	}

	tmp, err := filemove.CreateTemporary(filepath.Dir(old.Path))
	if err != nil {
		return File{}, fmt.Errorf("failed to save %s: %w", old.Path, err)
	}
	defer func() {
		if removeErr := os.Remove(tmp.Name()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("failed to remove the unfinished sidecar: %w", removeErr))
		}
	}()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return File{}, fmt.Errorf("failed to write %s: %w", old.Path, err)
	}

	if old.Exists {
		// A new file belongs to whoever writes it, which can lock others out of
		// a sidecar that they share.
		if err := keepOwner(tmp.Name(), info); err != nil {
			return File{}, fmt.Errorf("failed to replace %s: %w", old.Path, err)
		}
		// Finder tags and the like belong to the file, not to its content.
		copyAttributes(old.Path, tmp.Name())
	} else {
		if err := reserve(old.Path); errors.Is(err, fs.ErrExist) {
			return File{}, fmt.Errorf("failed to create %s: %w", old.Path, ErrChanged)
		} else if err != nil {
			return File{}, fmt.Errorf("failed to create %s: %w", old.Path, err)
		}
		defer func() {
			// Only a failure leaves the reservation in place.
			if err != nil && filemove.IsReservation(old.Path, reservedFor(old.Path)) {
				err = errors.Join(err, os.Remove(old.Path))
			}
		}()
		// The reservation was created like any new file, with the user's umask.
		if info, err = os.Lstat(old.Path); err != nil {
			return File{}, fmt.Errorf("failed to inspect %s: %w", old.Path, err)
		}
	}
	// Some file systems have no permissions, which must not stop the rating.
	if err := os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		logDebug("sidecar: permissions not set", "path", old.Path, "error", err)
	}

	written, err := os.Stat(tmp.Name())
	if err != nil {
		return File{}, fmt.Errorf("failed to inspect the new %s: %w", old.Path, err)
	}
	err = filemove.RetryWhileBusy(func() error {
		// Time passes between tries, so every one looks again.
		if err := unchanged(old); err != nil {
			return err
		}
		if err := stillWanted(); err != nil {
			return err
		}
		return os.Rename(tmp.Name(), old.Path)
	})
	if err != nil {
		return File{}, fmt.Errorf("failed to save %s: %w", old.Path, err)
	}
	return File{Path: old.Path, Exists: true, Data: data, Size: written.Size(), ModTime: written.ModTime()}, nil
}

// writable returns the info of the file at path, if it may be replaced. A rename
// would replace a read-only file as well, against the wish of whoever locked it.
func writable(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to inspect %s: %w", path, err)
	}
	if linked(info) {
		// The other names would keep the old rating and no longer be this file.
		return nil, fmt.Errorf("failed to replace %s, which has several names: %w", path, ErrRefused)
	}
	// The mode says whether the owner locked the file, and the system whether we
	// may write it: it can belong to someone else in a folder that we share.
	if !imports.IsFile(path, info.Mode()) || info.Mode().Perm()&0o200 == 0 || !mayWrite(path) {
		return nil, fmt.Errorf("failed to replace %s, which is read-only or not a file: %w", path, ErrRefused)
	}
	return info, nil
}

// unchanged checks that the name still holds what was read, or is still only
// reserved.
func unchanged(old *File) error {
	if !old.Exists {
		if !filemove.IsReservation(old.Path, reservedFor(old.Path)) {
			return ErrChanged
		}
		return nil
	}
	if _, err := writable(old.Path); err != nil {
		return err
	}
	now, err := read(old.Path)
	if err != nil {
		return err
	}
	if !now.Exists || !bytes.Equal(now.Data, old.Data) {
		return ErrChanged
	}
	return nil
}

func logDebug(message string, args ...any) {
	if logger.Log != nil {
		logger.Log.Debug(message, args...)
	}
}
