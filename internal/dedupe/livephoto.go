package dedupe

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/raw"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"
)

// An iPhone stores a Live Photo as a still and a video with the same name. A name
// alone is no proof: an ordinary video can share it, for example after two cameras
// were copied into one folder. Apple therefore writes the same identifier into
// both files, and only that pairs them here. A video without it stays in place.

// Where the identifier is stored.
const (
	// makerNoteHeader starts the Apple maker note in the EXIF data of the still.
	makerNoteHeader = "Apple iOS\x00"
	// tagContentIdentifier is the maker note entry that holds the identifier.
	tagContentIdentifier = 0x0011
	// contentIdentifierKey names the identifier in the metadata of the video.
	contentIdentifierKey = "com.apple.quicktime.content.identifier"
)

// Limits for untrusted files. Real Live Photos stay far below all of them.
const (
	maxStillScan        = 64 << 20 // bytes of a still that are searched for the maker note
	maxMakerNotes       = 16       // maker notes looked at in one still
	maxMakerNoteEntries = 512
	maxIdentifier       = 128
	maxBoxes            = 1024 // boxes looked at on one level of a video
	maxMetadata         = 1 << 20
)

const stillChunk = 64 << 10

// attachLiveVideos adds the video of each Live Photo to the files that move with
// the photo. It returns the edit files and other files that are still unclaimed.
//
// A video that several photos could own stays where it is, because moving it could
// take it away from a photo that is kept.
func attachLiveVideos(ctx context.Context, photos []*PhotoInfo, sidecars, otherFiles []string) (restSidecars, restOther []string, err error) {
	videos := make(map[raw.ShotKey][]string)
	for _, path := range otherFiles {
		if strings.EqualFold(filepath.Ext(path), raw.LiveVideoExt) {
			videos[raw.ShotKeyOf(path)] = append(videos[raw.ShotKeyOf(path)], path)
		}
	}
	if len(videos) == 0 {
		return sidecars, otherFiles, nil
	}
	candidates := make(map[raw.ShotKey][]*PhotoInfo)
	for _, p := range photos {
		if key := raw.ShotKeyOf(p.Path); len(videos[key]) > 0 {
			candidates[key] = append(candidates[key], p)
		}
	}

	// Reading is slow on memory cards, so shots are checked in parallel.
	keys := make([]raw.ShotKey, 0, len(candidates))
	for key := range candidates {
		keys = append(keys, key)
	}
	matches := make([][]liveMatch, len(keys))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(runtime.NumCPU())
	for i, key := range keys {
		g.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			matches[i] = matchLiveVideos(candidates[key], videos[key])
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, nil, err
	}

	owners := make(map[string]*PhotoInfo) // by video
	for _, found := range matches {
		for _, m := range found {
			m.owner.Sidecars = append(m.owner.Sidecars, m.video)
			owners[m.video] = m.owner
		}
	}
	claimed := attachVideoEdits(owners, videos, sidecars)
	for video := range owners {
		claimed[video] = true
	}
	if logger.Log != nil {
		logger.Log.Debug("dedupe: paired Live Photo videos", "sameName", len(candidates), "claimedFiles", len(claimed))
	}
	isClaimed := func(path string) bool { return claimed[path] }
	return slices.DeleteFunc(slices.Clone(sidecars), isClaimed), slices.DeleteFunc(slices.Clone(otherFiles), isClaimed), nil
}

// attachVideoEdits adds the edit files that some editors keep for a video, such as
// "IMG_1.MOV.xmp", to the photo that owns the video. It returns the added files.
func attachVideoEdits(owners map[string]*PhotoInfo, videos map[raw.ShotKey][]string, sidecars []string) map[string]bool {
	// Tools mix cases, but on some disks IMG_1.MOV and img_1.mov are two videos.
	byLowerPath := make(map[string][]string)
	for _, sameName := range videos {
		for _, video := range sameName {
			byLowerPath[strings.ToLower(video)] = append(byLowerPath[strings.ToLower(video)], video)
		}
	}
	added := make(map[string]bool)
	for _, sidecar := range sidecars {
		video := strings.TrimSuffix(sidecar, filepath.Ext(sidecar))
		if candidates := byLowerPath[strings.ToLower(video)]; !slices.Contains(candidates, video) {
			if len(candidates) != 1 {
				continue
			}
			video = candidates[0]
		}
		if owner := owners[video]; owner != nil {
			owner.Sidecars = append(owner.Sidecars, sidecar)
			added[sidecar] = true
		}
	}
	return added
}

// liveMatch is a video and the only photo that it belongs to.
type liveMatch struct {
	owner *PhotoInfo
	video string
}

// matchLiveVideos pairs the videos of one name with the photos of that name.
func matchLiveVideos(photos []*PhotoInfo, videos []string) []liveMatch {
	ids := make([][]string, len(photos))
	for i, p := range photos {
		for _, file := range p.PhotoFiles() {
			// A Live Photo still is a HEIC or a JPEG, never a RAW file.
			if ext := filepath.Ext(file); !raw.IsHEICExt(ext) && !raw.IsJPEGExt(ext) {
				continue
			}
			id, err := stillIdentifier(file)
			if err != nil {
				logUnpaired("dedupe: still has no readable identifier", file, err)
				// An unreadable still could own the video as well as another photo.
				if !errors.Is(err, errNoIdentifier) && len(photos) > 1 {
					return nil
				}
				continue
			}
			ids[i] = append(ids[i], id)
		}
	}

	var matches []liveMatch
	for _, video := range videos {
		id, err := videoIdentifier(video)
		if err != nil {
			logUnpaired("dedupe: video is not part of a Live Photo", video, err)
			continue
		}
		var owners []*PhotoInfo
		for i, p := range photos {
			if slices.ContainsFunc(ids[i], func(still string) bool { return strings.EqualFold(still, id) }) {
				owners = append(owners, p)
			}
		}
		if len(owners) != 1 {
			logUnpaired("dedupe: video has no clear owner, leaving it", video, fmt.Errorf("%d photos match", len(owners)))
			continue
		}
		matches = append(matches, liveMatch{owner: owners[0], video: video})
	}
	return matches
}

func logUnpaired(message, path string, reason error) {
	if logger.Log != nil {
		logger.Log.Debug(message, "path", path, "reason", reason)
	}
}

var errNoIdentifier = errors.New("no Live Photo identifier")

// openRegular opens a file for reading. Links and devices are refused: a link
// cannot be moved, and reading a pipe would never end.
func openRegular(path string) (*os.File, int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to inspect: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to open: %w", err)
	}
	return f, info.Size(), nil
}

// stillIdentifier returns the identifier in the Apple maker note of a photo.
//
// JPEG and HEIC store EXIF data in different containers, but the maker note is
// found the same way in both: it has its own header, and its offsets count from
// that header. Searching for the header therefore needs neither container parser.
func stillIdentifier(path string) (string, error) {
	f, size, err := openRegular(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read-only

	// The chunks overlap, so that a header on a boundary is found.
	overlap := len(makerNoteHeader) - 1
	buf := make([]byte, stillChunk+overlap)
	found := 0
	for pos := int64(0); pos < min(size, maxStillScan); pos += stillChunk {
		n, err := f.ReadAt(buf, pos)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("failed to read: %w", err)
		}
		for start := 0; ; start++ {
			i := bytes.Index(buf[start:n], []byte(makerNoteHeader))
			if i < 0 {
				break
			}
			start += i
			if id, ok := makerNoteIdentifier(io.NewSectionReader(f, pos+int64(start), size-pos-int64(start))); ok {
				return id, nil
			}
			if found++; found >= maxMakerNotes {
				return "", errNoIdentifier
			}
		}
	}
	return "", errNoIdentifier
}

// makerNoteIdentifier reads the identifier from a maker note that starts at the
// beginning of r. The header is followed by a version, the byte order and one
// TIFF-style directory.
func makerNoteIdentifier(r io.ReaderAt) (string, bool) {
	var header [16]byte
	if _, err := r.ReadAt(header[:], 0); err != nil {
		return "", false
	}
	var order binary.ByteOrder
	switch string(header[12:14]) {
	case "MM":
		order = binary.BigEndian
	case "II":
		order = binary.LittleEndian
	default:
		return "", false
	}
	count := int(order.Uint16(header[14:]))
	if count > maxMakerNoteEntries {
		return "", false
	}
	entries := make([]byte, count*12)
	if _, err := r.ReadAt(entries, int64(len(header))); err != nil {
		return "", false
	}
	for e := entries; len(e) > 0; e = e[12:] {
		const typeASCII = 2
		length := order.Uint32(e[4:])
		if order.Uint16(e) != tagContentIdentifier || order.Uint16(e[2:]) != typeASCII || length <= 4 || length > maxIdentifier {
			continue
		}
		value := make([]byte, length)
		if _, err := r.ReadAt(value, int64(order.Uint32(e[8:]))); err != nil {
			return "", false
		}
		value, _, _ = bytes.Cut(value, []byte{0})
		return string(value), len(value) > 0
	}
	return "", false
}

// videoIdentifier returns the identifier in the metadata of a QuickTime video.
// Only box headers and the metadata are read, so the video data is skipped.
func videoIdentifier(path string) (string, error) {
	f, size, err := openRegular(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read-only

	movie, ok := childBox(f, size, "moov")
	if !ok {
		return "", errNoIdentifier
	}
	meta, ok := childBox(movie, movie.Size(), "meta")
	if !ok {
		// Tools that rewrite a video, FFmpeg among them, move it into the user data.
		var userData *io.SectionReader
		if userData, ok = childBox(movie, movie.Size(), "udta"); ok {
			meta, ok = childBox(userData, userData.Size(), "meta")
		}
	}
	if !ok {
		return "", errNoIdentifier
	}
	// MP4 puts a version before the first box of "meta", QuickTime does not.
	var first [8]byte
	if _, err := meta.ReadAt(first[:], 0); err != nil {
		return "", errNoIdentifier
	}
	if string(first[4:]) != "hdlr" {
		meta = io.NewSectionReader(meta, 4, meta.Size()-4)
	}

	index := keyIndex(meta, contentIdentifierKey)
	list, ok := childBox(meta, meta.Size(), "ilst")
	if index == 0 || !ok {
		return "", errNoIdentifier
	}
	// The items of the list are named after the position of their key.
	item, ok := childBox(list, list.Size(), string(binary.BigEndian.AppendUint32(nil, index)))
	if !ok {
		return "", errNoIdentifier
	}
	data, ok := childBox(item, item.Size(), "data")
	// The value follows a type and a locale.
	if !ok || data.Size() <= 8 || data.Size() > 8+maxIdentifier {
		return "", errNoIdentifier
	}
	value := make([]byte, data.Size()-8)
	if _, err := data.ReadAt(value, 8); err != nil {
		return "", errNoIdentifier
	}
	value, _, _ = bytes.Cut(value, []byte{0})
	if len(value) == 0 {
		return "", errNoIdentifier
	}
	return string(value), nil
}

// keyIndex returns the position of a name in the "keys" box of meta, counting
// from 1, or 0 if it is not there.
func keyIndex(meta *io.SectionReader, name string) uint32 {
	keys, ok := childBox(meta, meta.Size(), "keys")
	if !ok || keys.Size() < 8 || keys.Size() > maxMetadata {
		return 0
	}
	data := make([]byte, keys.Size())
	if _, err := keys.ReadAt(data, 0); err != nil {
		return 0
	}
	count := binary.BigEndian.Uint32(data[4:])
	data = data[8:]
	// Each entry is its length, a namespace and the name.
	for index := uint32(1); index <= count && len(data) >= 8; index++ {
		length := binary.BigEndian.Uint32(data)
		if length < 8 || uint64(length) > uint64(len(data)) {
			return 0
		}
		if string(data[8:length]) == name {
			return index
		}
		data = data[length:]
	}
	return 0
}

// childBox returns the content of the first box of the given type among the boxes
// in the first size bytes of r.
func childBox(r io.ReaderAt, size int64, kind string) (*io.SectionReader, bool) {
	var pos int64
	for i := 0; i < maxBoxes && size-pos >= 8; i++ {
		var header [16]byte
		if _, err := r.ReadAt(header[:8], pos); err != nil {
			return nil, false
		}
		length, start := int64(binary.BigEndian.Uint32(header[:4])), int64(8)
		switch length {
		case 0: // the box reaches the end
			length = size - pos
		case 1: // the real length follows
			if _, err := r.ReadAt(header[8:], pos+8); err != nil {
				return nil, false
			}
			length, start = int64(binary.BigEndian.Uint64(header[8:])), 16 //nolint:gosec // a negative result is rejected below
		}
		if length < start || length > size-pos {
			return nil, false
		}
		if string(header[4:8]) == kind {
			return io.NewSectionReader(r, pos+start, length-start), true
		}
		pos += length
	}
	return nil, false
}
