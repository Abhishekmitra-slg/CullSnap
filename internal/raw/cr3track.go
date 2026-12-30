package raw

import (
	"cullsnap/internal/logger"
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
)

// Limits that keep a crafted file from costing much time or memory. A full-size
// JPEG from a Canon body is a few megabytes, its header sits at the start, and a
// file has only a handful of tracks.
const (
	maxTrackJPEG  = 64 << 20
	maxJPEGHeader = 1 << 20
	maxTracks     = 8
)

// sample is where one track's picture is stored in the file.
type sample struct {
	offset, size int64
}

// findTrackJPEG returns the largest JPEG stored as a track. CR3 keeps the
// full-resolution JPEG there; the PRVW box only holds a screen-sized copy, which
// is too small to judge focus. The sensor data is a track too, but not a JPEG.
func findTrackJPEG(r io.ReaderAt, fileSize int64) ([]byte, error) {
	var best sample
	bestPixels := 0

	var tracks []sample
	if moov := childBoxes(r, 0, fileSize, "moov"); len(moov) > 0 {
		tracks = childBoxes(r, moov[0].offset, moov[0].offset+moov[0].size, "trak")
	}
	for _, trak := range tracks[:min(len(tracks), maxTracks)] {
		s, ok := trackSample(r, trak)
		if !ok || s.size > maxTrackJPEG || s.offset < 0 || s.offset > fileSize-s.size {
			continue
		}
		cfg, err := jpeg.DecodeConfig(io.NewSectionReader(r, s.offset, min(s.size, maxJPEGHeader)))
		if err != nil {
			continue // not a JPEG
		}
		if pixels := cfg.Width * cfg.Height; pixels > bestPixels {
			best, bestPixels = s, pixels
		}
	}
	if bestPixels == 0 {
		return nil, errors.New("cr3: no JPEG track found")
	}

	data := make([]byte, best.size)
	if _, err := r.ReadAt(data, best.offset); err != nil {
		return nil, fmt.Errorf("cr3: read JPEG track: %w", err)
	}
	logger.Log.Debug("cr3: found JPEG track", "offset", best.offset, "size", best.size)
	return data, nil
}

// trackSample reads the position of a track's first sample from its sample table.
func trackSample(r io.ReaderAt, trak sample) (sample, bool) {
	box := trak
	for _, name := range []string{"mdia", "minf", "stbl"} {
		found := childBoxes(r, box.offset, box.offset+box.size, name)
		if len(found) == 0 {
			return sample{}, false
		}
		box = found[0]
	}

	var s sample
	end := box.offset + box.size

	// stsz: version and flags, a size shared by all samples (0 if they differ),
	// the sample count, then one size per sample.
	for _, stsz := range childBoxes(r, box.offset, end, "stsz") {
		var buf [16]byte
		n, _ := r.ReadAt(buf[:min(stsz.size, 16)], stsz.offset)
		if n >= 8 {
			s.size = int64(binary.BigEndian.Uint32(buf[4:8]))
		}
		if s.size == 0 && n >= 16 {
			s.size = int64(binary.BigEndian.Uint32(buf[12:16]))
		}
	}

	// co64 and stco: version and flags, the entry count, then the offsets.
	for _, co := range childBoxes(r, box.offset, end, "co64") {
		var buf [16]byte
		if co.size >= 16 {
			if _, err := r.ReadAt(buf[:], co.offset); err == nil {
				s.offset = int64(binary.BigEndian.Uint64(buf[8:16]))
			}
		}
	}
	for _, co := range childBoxes(r, box.offset, end, "stco") {
		var buf [12]byte
		if co.size >= 12 {
			if _, err := r.ReadAt(buf[:], co.offset); err == nil {
				s.offset = int64(binary.BigEndian.Uint32(buf[8:12]))
			}
		}
	}

	return s, s.offset > 0 && s.size > 0
}

// childBoxes returns the payloads of the boxes called name directly inside
// [start, end). It stops at the first box that does not fit.
func childBoxes(r io.ReaderAt, start, end int64, name string) []sample {
	// Real files have a handful of boxes per level; a crafted one must not make
	// us collect millions.
	const maxBoxes = 1024

	var found []sample
	offset := start
	for range maxBoxes {
		if offset > end-8 {
			break
		}
		var header [16]byte
		if _, err := r.ReadAt(header[:8], offset); err != nil {
			break
		}
		size, headerSize := int64(binary.BigEndian.Uint32(header[0:4])), int64(8)
		if size == 1 {
			if _, err := r.ReadAt(header[8:], offset+8); err != nil {
				break
			}
			size, headerSize = int64(binary.BigEndian.Uint64(header[8:])), 16
		}
		if size < headerSize || size > end-offset {
			break
		}
		if string(header[4:8]) == name {
			found = append(found, sample{offset: offset + headerSize, size: size - headerSize})
		}
		offset += size
	}
	return found
}
