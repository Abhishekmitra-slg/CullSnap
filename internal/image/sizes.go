package image

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"cullsnap/internal/logger"
	"cullsnap/internal/safely"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"github.com/disintegration/imaging"
)

// Size names one of the prepared copies of a photo that are larger than its thumbnail.
type Size string

const (
	// SizeLarge is for grid cells and filmstrips that need more than a thumbnail has.
	SizeLarge Size = "large"
	// SizeScreen fills the pane of the large view. A decoded 24 megapixel original
	// takes 96 MB, so reading ahead with originals would take half a gigabyte.
	SizeScreen Size = "screen"
)

type sizeSpec struct {
	longEdge int
	// limit is what the copies of this size may take up on the disk.
	limit int64
}

var sizeSpecs = map[Size]sizeSpec{
	SizeLarge:  {longEdge: 640, limit: 1 << 30},
	SizeScreen: {longEdge: 2560, limit: 3 << 30},
}

const (
	// sizedVersion changes when the copies are made differently.
	sizedVersion = "1"
	sizedQuality = 85
	// makersPerSize limits the copies of one size that are made at the same time.
	makersPerSize = 2
	// trimTarget is the part of the limit that stays after the limit was passed, so
	// that not every further folder causes another removal.
	trimTarget = 0.8
	// touchAfter is how old the time of a file is before using it sets it again. The
	// time says which files were unused the longest.
	touchAfter = 24 * time.Hour
	// staleTemp is the age at which a temporary file was left behind by a crash.
	staleTemp = time.Hour
	// releaseAfter is how long no copy was made before memory is returned.
	releaseAfter = 2 * time.Second
)

// The limit on disk space removes files, so it only ever touches names that this code
// made, also if the user points the cache at a folder with other files.
var (
	sizedName = regexp.MustCompile(`^cullsnap-[0-9a-f]{32}\.jpg$`)
	tempName  = regexp.MustCompile(`^cullsnap-[0-9]+\.tmp$`)
)

// ParseSize returns the size of that name.
func ParseSize(name string) (Size, bool) {
	_, ok := sizeSpecs[Size(name)]
	return Size(name), ok
}

// ErrUseOriginal is returned for a picture that is shown from its original: it is not
// larger than the size, or a copy could not show its colors.
var ErrUseOriginal = errors.New("the picture needs no smaller copy")

// Sizes makes and keeps the prepared copies of photos.
type Sizes struct {
	ctx   context.Context // ends the waiting when the app shuts down
	dir   string
	slots map[Size]chan struct{}

	mu      sync.Mutex
	flights map[string]*flight // by the file being made
	release *time.Timer        // returns memory once no copies are made anymore
}

// flight is one copy being made, shared by all requests for it.
type flight struct {
	done     chan struct{}
	cancel   context.CancelFunc
	waiting  int
	decoding bool // a decode cannot be stopped, so the flight stays to be joined
	err      error
}

// NewSizes keeps the copies in folders below cacheDir until ctx is done.
func NewSizes(ctx context.Context, cacheDir string) *Sizes {
	slots := make(map[Size]chan struct{}, len(sizeSpecs))
	for size := range sizeSpecs {
		slots[size] = make(chan struct{}, makersPerSize)
	}
	return &Sizes{ctx: ctx, dir: cacheDir, slots: slots, flights: map[string]*flight{}}
}

// Get returns the file with the copy of a photo in the given size, and makes it first
// if there is none. key identifies the content of the photo. open returns the JPEG that
// the copy is made from, and is only called if it is needed.
//
// Requests for one copy share its making. If all of them give up before it started to
// decode, it does not decode. A decode that started runs to its end and is stored, and
// later requests join it.
func (s *Sizes) Get(ctx context.Context, size Size, key string, open func() (io.ReadSeekCloser, error)) (string, error) {
	spec, ok := sizeSpecs[size]
	if !ok {
		return "", fmt.Errorf("unknown picture size %q", size)
	}
	sum := sha256.Sum256([]byte(sizedVersion + "\x00" + key))
	target := filepath.Join(s.dir, string(size), fmt.Sprintf("cullsnap-%x.jpg", sum[:16]))
	if Touch(target) {
		return target, nil
	}

	s.mu.Lock()
	f := s.flights[target]
	if f == nil {
		making, cancel := context.WithCancel(s.ctx)
		f = &flight{done: make(chan struct{}), cancel: cancel}
		s.flights[target] = f
		if s.release != nil {
			s.release.Stop()
		}
		go s.run(making, f, size, spec.longEdge, target, open)
	}
	f.waiting++
	s.mu.Unlock()

	select {
	case <-f.done:
		if f.err != nil {
			return "", f.err
		}
		return target, nil
	case <-ctx.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		if f.waiting--; f.waiting == 0 && !f.decoding {
			f.cancel()
			if s.flights[target] == f {
				delete(s.flights, target)
			}
		}
		return "", ctx.Err()
	}
}

func (s *Sizes) run(ctx context.Context, f *flight, size Size, longEdge int, target string, open func() (io.ReadSeekCloser, error)) {
	defer f.cancel()
	// A photo that makes a decoder panic must not end the app.
	f.err = safely.Do("picture copy", func() error {
		select {
		case s.slots[size] <- struct{}{}:
			defer func() { <-s.slots[size] }()
		case <-ctx.Done():
			return ctx.Err()
		}
		// A free slot and a cancelled request can be ready at once.
		if err := ctx.Err(); err != nil {
			return err
		}
		return makeCopy(ctx, longEdge, target, open, func() error { return s.startDecode(ctx, f) })
	})

	s.mu.Lock()
	if s.flights[target] == f {
		delete(s.flights, target)
	}
	if len(s.flights) == 0 {
		// Go would keep the memory of the full photos until its next collection, which
		// can be minutes away while the app is idle. It waits, because a collection after
		// every photo would slow down someone who goes through them.
		if s.release != nil {
			s.release.Stop()
		}
		s.release = time.AfterFunc(releaseAfter, debug.FreeOSMemory)
	}
	s.mu.Unlock()
	close(f.done)
}

// startDecode marks that a flight decodes from now on, unless everyone gave it up.
func (s *Sizes) startDecode(ctx context.Context, f *flight) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	f.decoding = true
	return nil
}

// makeCopy writes a smaller copy of the JPEG that open returns to target.
func makeCopy(ctx context.Context, longEdge int, target string, open func() (io.ReadSeekCloser, error), start func() error) error {
	if Touch(target) {
		return nil // made by an earlier flight that everyone had given up
	}
	begun := time.Now()
	source, err := open()
	if err != nil {
		return fmt.Errorf("failed to open the picture: %w", err)
	}
	defer func() { _ = source.Close() }() // read-only

	config, format, err := image.DecodeConfig(source)
	if err != nil {
		return fmt.Errorf("failed to read the picture header: %w", err)
	}
	if format != "jpeg" || config.ColorModel == color.CMYKModel || max(config.Width, config.Height) <= longEdge {
		return ErrUseOriginal
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to read the picture: %w", err)
	}
	// The JPEG writer of Go drops the color profile, without which a wide-gamut photo
	// looks duller than its original.
	profile := iccSegments(source)
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to read the picture: %w", err)
	}

	small, err := decodeWhen(ctx, source, true, start, func(img image.Image) image.Image {
		return shrinkToLongEdge(img, longEdge)
	})
	if err != nil {
		return fmt.Errorf("failed to decode the picture: %w", err)
	}

	if err := storeWithProfile(small, config.ColorModel, profile, target); err != nil {
		return err
	}
	logger.Log.Debug("image: picture copy made", "file", filepath.Base(target), "longEdge", longEdge, "duration", time.Since(begun))
	return nil
}

// storeWithProfile stores what was made of a JPEG with the source's color model,
// keeping a gray one gray, and its color profile if that still fits.
func storeWithProfile(img image.Image, source color.Model, profile []byte, target string) error {
	space := "RGB "
	if source == color.GrayModel {
		space = "GRAY"
		gray := image.NewGray(img.Bounds())
		for y := gray.Rect.Min.Y; y < gray.Rect.Max.Y; y++ {
			for x := gray.Rect.Min.X; x < gray.Rect.Max.X; x++ {
				gray.Set(x, y, img.At(x, y))
			}
		}
		img = gray
	}
	if profileSpace(profile) != space {
		profile = nil // a profile for other channels than the copy has
	}
	return storeCopy(img, profile, target)
}

// shrinkToLongEdge shrinks a photo that is far larger than wanted in two steps, because
// the sharp filter is slow on many pixels. For a smaller one the first step would cost
// more than it saves: 24 megapixels to 2560 pixels took 210 ms directly and 470 ms in
// two steps.
func shrinkToLongEdge(img image.Image, longEdge int) image.Image {
	width, height := 0, longEdge
	long := img.Bounds().Dy()
	wide := img.Bounds().Dx() >= img.Bounds().Dy()
	if wide {
		width, height = longEdge, 0
		long = img.Bounds().Dx()
	}
	if long > 3*longEdge {
		img = imaging.Resize(img, 2*width, 2*height, imaging.Box)
	}
	return imaging.Resize(img, width, height, imaging.CatmullRom)
}

const iccHeader = "ICC_PROFILE\x00"

// iccSegments returns the segments of a JPEG that hold its color profile, each as it is
// in the file. It returns nil for a damaged file.
func iccSegments(r io.Reader) []byte {
	br := bufio.NewReader(r)
	var start [2]byte
	if _, err := io.ReadFull(br, start[:]); err != nil || start != [2]byte{0xFF, 0xD8} {
		return nil
	}
	var segments []byte
	for {
		var head [4]byte
		if _, err := io.ReadFull(br, head[:2]); err != nil || head[0] != 0xFF {
			return segments
		}
		for head[1] == 0xFF { // fill bytes before a marker
			b, err := br.ReadByte()
			if err != nil {
				return segments
			}
			head[1] = b
		}
		if head[1] == 0xDA || head[1] == 0xD9 { // the picture data begins
			return segments
		}
		if head[1] == 0x01 || (head[1] >= 0xD0 && head[1] <= 0xD7) { // markers without data
			continue
		}
		if _, err := io.ReadFull(br, head[2:]); err != nil {
			return segments
		}
		length := int(binary.BigEndian.Uint16(head[2:]))
		if length < 2 {
			return segments
		}
		data := make([]byte, length-2)
		if _, err := io.ReadFull(br, data); err != nil {
			return segments
		}
		if head[1] == 0xE2 && bytes.HasPrefix(data, []byte(iccHeader)) {
			segments = append(append(segments, head[:]...), data...)
		}
	}
}

// profileSpace returns the color space that the profile in segments is for, such as
// "RGB " or "GRAY".
func profileSpace(segments []byte) string {
	// Before the profile come the marker and length, the header and two counters. The
	// space is at byte 16 of the profile.
	const first = 4 + len(iccHeader) + 2
	for len(segments) >= first {
		end := 2 + int(binary.BigEndian.Uint16(segments[2:]))
		if end > len(segments) || end < first {
			return ""
		}
		if segments[first-2] == 1 && end >= first+20 {
			return string(segments[first+16 : first+20])
		}
		segments = segments[end:]
	}
	return ""
}

// storeCopy writes under a temporary name first, so that no partial file is ever
// visible.
func storeCopy(img image.Image, profile []byte, target string) error {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: sizedQuality}); err != nil {
		return fmt.Errorf("failed to encode the picture copy: %w", err)
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed to create the folder for picture copies: %w", err)
	}
	f, err := os.CreateTemp(dir, "cullsnap-*.tmp") // readable only by the user
	if err != nil {
		return fmt.Errorf("failed to create the picture copy: %w", err)
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone already if all went well

	data := encoded.Bytes()
	// The profile goes right after the two bytes that start a JPEG.
	for _, part := range [][]byte{data[:2], profile, data[2:]} {
		if _, err := f.Write(part); err != nil {
			_ = f.Close()
			return fmt.Errorf("failed to write the picture copy: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close the picture copy: %w", err)
	}
	if err := os.Rename(f.Name(), target); err != nil {
		// Windows does not replace a file that is being read, which is then as good.
		if Touch(target) {
			return nil
		}
		return fmt.Errorf("failed to store the picture copy: %w", err)
	}
	return nil
}

// Touch reports whether the file is there, and notes that it was used. An empty file
// counts as missing: a power cut can leave one, which would show as a blank photo.
func Touch(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	if now := time.Now(); now.Sub(info.ModTime()) > touchAfter {
		if err := os.Chtimes(path, now, now); err != nil {
			logger.Log.Debug("image: failed to note the use of a picture copy", "file", filepath.Base(path), "error", err)
		}
	}
	return true
}

// TrimSizes removes the picture copies below cacheDir that were unused the longest,
// for each size that takes up more than its limit. It never removes other files. It
// stops when ctx is done.
func TrimSizes(ctx context.Context, cacheDir string) error {
	var errs []error
	for size, spec := range sizeSpecs {
		if err := trimFolder(ctx, filepath.Join(cacheDir, string(size)), spec.limit); err != nil {
			errs = append(errs, fmt.Errorf("failed to limit the %s pictures: %w", size, err))
		}
	}
	if err := trimFolder(ctx, filepath.Join(cacheDir, faceCropDir), faceCropLimit); err != nil {
		errs = append(errs, fmt.Errorf("failed to limit the face pictures: %w", err))
	}
	return errors.Join(errs...)
}

func trimFolder(ctx context.Context, dir string, limit int64) error {
	return trimMatching(ctx, dir, limit, sizedName, tempName)
}

// trimMatching is trimFolder for files with other names. Only regular files directly
// in dir whose name matches copyName or leftoverName are ever removed.
func trimMatching(ctx context.Context, dir string, limit int64, copyName, leftoverName *regexp.Regexp) error {
	// A link could lead anywhere, so it is left alone.
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		logger.Log.Warn("image: not a folder, so nothing is removed", "path", dir)
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var copies []fs.FileInfo
	var total int64
	for _, entry := range entries {
		ours := copyName.MatchString(entry.Name())
		temp := leftoverName != nil && leftoverName.MatchString(entry.Name())
		if !entry.Type().IsRegular() || (!ours && !temp) {
			continue
		}
		file, err := entry.Info()
		if err != nil {
			continue // gone meanwhile
		}
		if temp {
			if time.Since(file.ModTime()) > staleTemp {
				_ = os.Remove(filepath.Join(dir, file.Name())) // tried again next time
			}
			continue
		}
		copies = append(copies, file)
		total += file.Size()
	}
	if total <= limit {
		return nil
	}

	sort.Slice(copies, func(i, j int) bool { return copies[i].ModTime().Before(copies[j].ModTime()) })
	target := int64(float64(limit) * trimTarget)
	removed := 0
	for _, file := range copies {
		if total <= target || ctx.Err() != nil {
			break
		}
		if err := os.Remove(filepath.Join(dir, file.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			logger.Log.Debug("image: failed to remove a picture copy", "file", file.Name(), "error", err)
			continue
		}
		total -= file.Size()
		removed++
	}
	logger.Log.Info("image: removed old picture copies", "folder", filepath.Base(dir), "removed", removed, "bytesLeft", total)
	return nil
}
