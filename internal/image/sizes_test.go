package image

import (
	"bytes"
	"context"
	"cullsnap/internal/logger"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/disintegration/imaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests of this package log, also when only some of them run.
func TestMain(m *testing.M) {
	if err := logger.Init(os.DevNull); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

type memoryFile struct{ *bytes.Reader }

func (memoryFile) Close() error { return nil }

func opener(data []byte) func() (io.ReadSeekCloser, error) {
	return func() (io.ReadSeekCloser, error) { return memoryFile{bytes.NewReader(data)}, nil }
}

func jpegOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	return buf.Bytes()
}

func colorPhoto(width, height int) image.Image {
	return imaging.New(width, height, color.NRGBA{R: 200, G: 40, B: 40, A: 255})
}

// profileSegment is an APP2 segment with a color profile of the given color space.
func profileSegment(space string, sequence, count byte, filler string) []byte {
	profile := make([]byte, 128)
	copy(profile[16:], space)
	profile = append(profile, filler...)
	data := append([]byte(iccHeader), sequence, count)
	data = append(data, profile...)
	segment := []byte{0xFF, 0xE2, 0, 0}
	binary.BigEndian.PutUint16(segment[2:], uint16(len(data)+2))
	return append(segment, data...)
}

func withSegments(photo []byte, segments ...[]byte) []byte {
	out := append([]byte{}, photo[:2]...)
	for _, segment := range segments {
		out = append(out, segment...)
	}
	return append(out, photo[2:]...)
}

func readCopy(t *testing.T, path string) (image.Config, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	return config, data
}

func TestSizesGet(t *testing.T) {
	var pngPhoto bytes.Buffer
	require.NoError(t, png.Encode(&pngPhoto, colorPhoto(900, 600)))

	tests := []struct {
		name     string
		size     Size
		photo    []byte
		want     image.Point
		original bool
	}{
		{name: "large landscape", size: SizeLarge, photo: jpegOf(t, colorPhoto(1600, 800)), want: image.Pt(640, 320)},
		{name: "large portrait", size: SizeLarge, photo: jpegOf(t, colorPhoto(800, 1600)), want: image.Pt(320, 640)},
		{name: "shrunk in one step", size: SizeLarge, photo: jpegOf(t, colorPhoto(1000, 500)), want: image.Pt(640, 320)},
		{name: "screen", size: SizeScreen, photo: jpegOf(t, colorPhoto(3000, 2000)), want: image.Pt(2560, 1707)},
		{name: "not larger than the size", size: SizeLarge, photo: jpegOf(t, colorPhoto(640, 480)), original: true},
		{name: "PNG", size: SizeLarge, photo: pngPhoto.Bytes(), original: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sizes := NewSizes(t.Context(), t.TempDir())
			path, err := sizes.Get(t.Context(), tt.size, "photo", opener(tt.photo))
			if tt.original {
				require.ErrorIs(t, err, ErrUseOriginal)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, string(tt.size), filepath.Base(filepath.Dir(path)))
			assert.Regexp(t, sizedName, filepath.Base(path))
			config, _ := readCopy(t, path)
			assert.Equal(t, tt.want, image.Pt(config.Width, config.Height))
		})
	}
}

func TestSizesGet_KeepsColorProfile(t *testing.T) {
	// A large profile is split over several segments.
	p3 := [][]byte{profileSegment("RGB ", 1, 2, "Display P3 one"), profileSegment("RGB ", 2, 2, "two")}
	adobe := [][]byte{profileSegment("RGB ", 1, 1, "Adobe RGB (1998)")}
	gray := [][]byte{profileSegment("GRAY", 1, 1, "Gray Gamma 1.8")}
	grayPhoto := image.NewGray(image.Rect(0, 0, 900, 600))

	tests := []struct {
		name     string
		photo    []byte
		segments [][]byte
		kept     bool
		model    color.Model
	}{
		{"Display P3 in two parts", jpegOf(t, colorPhoto(900, 600)), p3, true, color.YCbCrModel},
		{"Adobe RGB", jpegOf(t, colorPhoto(900, 600)), adobe, true, color.YCbCrModel},
		{"gray", jpegOf(t, grayPhoto), gray, true, color.GrayModel},
		{"profile for other channels", jpegOf(t, colorPhoto(900, 600)), gray, false, color.YCbCrModel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sizes := NewSizes(t.Context(), t.TempDir())
			path, err := sizes.Get(t.Context(), SizeLarge, "photo", opener(withSegments(tt.photo, tt.segments...)))
			require.NoError(t, err)
			config, data := readCopy(t, path)
			assert.Equal(t, tt.model, config.ColorModel)
			got := iccSegments(bytes.NewReader(data))
			if tt.kept {
				assert.Equal(t, bytes.Join(tt.segments, nil), got)
			} else {
				assert.Empty(t, got)
			}
		})
	}
}

func TestSizesGet_TurnsAsTheViewerDoes(t *testing.T) {
	// The size of the picture that each orientation gives, for 1600 x 800 stored.
	for orientation := 1; orientation <= 8; orientation++ {
		t.Run(fmt.Sprint(orientation), func(t *testing.T) {
			exif := []byte{
				0xFF, 0xE1, 0, 34, 'E', 'x', 'i', 'f', 0, 0, 'M', 'M', 0, 42, 0, 0, 0, 8,
				0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(orientation), 0, 0, 0, 0, 0, 0,
			}
			sizes := NewSizes(t.Context(), t.TempDir())
			path, err := sizes.Get(t.Context(), SizeLarge, "photo", opener(withSegments(jpegOf(t, colorPhoto(1600, 800)), exif)))
			require.NoError(t, err)
			config, _ := readCopy(t, path)
			want := image.Pt(640, 320)
			if orientation >= 5 {
				want = image.Pt(320, 640)
			}
			assert.Equal(t, want, image.Pt(config.Width, config.Height))
		})
	}
}

func TestSizesGet_ManyRequestsMakeOneCopy(t *testing.T) {
	sizes := NewSizes(t.Context(), t.TempDir())
	photo := jpegOf(t, colorPhoto(900, 600))
	var opened atomic.Int32
	release := make(chan struct{})
	open := func() (io.ReadSeekCloser, error) {
		opened.Add(1)
		<-release
		return opener(photo)()
	}

	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() {
			_, err := sizes.Get(t.Context(), SizeLarge, "photo", open)
			assert.NoError(t, err)
		})
	}
	require.Eventually(t, func() bool { return waiting(sizes) == 200 }, 5*time.Second, time.Millisecond)
	close(release)
	wg.Wait()
	assert.Equal(t, int32(1), opened.Load())
}

// waiting returns how many requests wait for a copy.
func waiting(s *Sizes) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, f := range s.flights {
		total += f.waiting
	}
	return total
}

func TestSizesGet_AbandonedRequestDoesNotStart(t *testing.T) {
	sizes := NewSizes(t.Context(), t.TempDir())
	// Both places for making large pictures are taken.
	for range makersPerSize {
		sizes.slots[SizeLarge] <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	var opened atomic.Int32
	done := make(chan error)
	go func() {
		_, err := sizes.Get(ctx, SizeLarge, "photo", func() (io.ReadSeekCloser, error) {
			opened.Add(1)
			return nil, errors.New("must not be opened")
		})
		done <- err
	}()
	require.Eventually(t, func() bool { return waiting(sizes) == 1 }, 5*time.Second, time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	for range makersPerSize {
		<-sizes.slots[SizeLarge]
	}

	// A later request makes its own copy.
	_, err := sizes.Get(t.Context(), SizeLarge, "photo", opener(jpegOf(t, colorPhoto(900, 600))))
	require.NoError(t, err)
	assert.Zero(t, opened.Load())
}

func TestSizesGet_AbandonedWhileWaitingForMemory(t *testing.T) {
	original := decodeBudget
	limit := newBudget(1)
	decodeBudget = func() *budget { return limit }
	t.Cleanup(func() { decodeBudget = original })
	require.True(t, limit.free.TryAcquire(1))

	dir := t.TempDir()
	sizes := NewSizes(t.Context(), dir)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := sizes.Get(ctx, SizeLarge, "photo", opener(jpegOf(t, colorPhoto(900, 600))))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	// Taking every place waits for the abandoned flight to end, which also reads the
	// budget that the cleanup puts back.
	for range makersPerSize {
		sizes.slots[SizeLarge] <- struct{}{}
	}
	assert.NoDirExists(t, filepath.Join(dir, string(SizeLarge)))
}

func TestSizesGet_PanicBecomesError(t *testing.T) {
	sizes := NewSizes(t.Context(), t.TempDir())
	_, err := sizes.Get(t.Context(), SizeLarge, "photo", func() (io.ReadSeekCloser, error) { panic("boom") })
	require.ErrorContains(t, err, "boom")
}

// fileAged writes a file of 100 bytes that was last used age ago.
func fileAged(t *testing.T, path string, age time.Duration) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, make([]byte, 100), 0o600))
	then := time.Now().Add(-age)
	require.NoError(t, os.Chtimes(path, then, then))
}

func TestTrimFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "large")
	name := func(i int) string { return filepath.Join(dir, fmt.Sprintf("cullsnap-%032x.jpg", i)) }
	for i := range 10 {
		fileAged(t, name(i), time.Duration(10-i)*48*time.Hour) // 0 is the oldest
	}
	// Nothing but what this code names may go, however old it is.
	others := []string{
		filepath.Join(dir, "holiday.jpg"),
		filepath.Join(dir, "cullsnap-holiday.jpg"),
		filepath.Join(dir, fmt.Sprintf("%032x.jpg", 1)),
		filepath.Join(dir, fmt.Sprintf("cullsnap-%032x.cr3", 1)),
		filepath.Join(dir, "sub", fmt.Sprintf("cullsnap-%032x.jpg", 1)),
		filepath.Join(root, fmt.Sprintf("cullsnap-%032x.jpg", 1)),
	}
	for _, path := range others {
		fileAged(t, path, 1000*time.Hour)
	}
	stale, fresh := filepath.Join(dir, "cullsnap-1.tmp"), filepath.Join(dir, "cullsnap-2.tmp")
	fileAged(t, stale, 2*time.Hour)
	fileAged(t, fresh, time.Minute)

	// 1000 bytes of copies are over the limit of 900, and 720 may stay.
	require.NoError(t, trimFolder(t.Context(), dir, 900))

	for i := range 10 {
		if i < 3 {
			assert.NoFileExists(t, name(i))
		} else {
			assert.FileExists(t, name(i))
		}
	}
	for _, path := range others {
		assert.FileExists(t, path)
	}
	assert.NoFileExists(t, stale)
	assert.FileExists(t, fresh)
}

func TestTrimFolder_LeavesLinksAlone(t *testing.T) {
	root := t.TempDir()
	elsewhere := filepath.Join(root, "elsewhere")
	photo := filepath.Join(elsewhere, fmt.Sprintf("cullsnap-%032x.jpg", 1))
	fileAged(t, photo, 100*time.Hour)

	dir := filepath.Join(root, "large")
	if err := os.Symlink(elsewhere, dir); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	require.NoError(t, trimFolder(t.Context(), dir, 1))
	assert.FileExists(t, photo)

	// A link with the name of a copy is not one.
	inside := filepath.Join(root, "screen")
	require.NoError(t, os.MkdirAll(inside, 0o700))
	link := filepath.Join(inside, fmt.Sprintf("cullsnap-%032x.jpg", 2))
	require.NoError(t, os.Symlink(photo, link))
	require.NoError(t, trimFolder(t.Context(), inside, 0))
	assert.FileExists(t, photo)
	_, err := os.Lstat(link)
	assert.NoError(t, err)
}

func TestTrimSizes_NoFolders(t *testing.T) {
	assert.NoError(t, TrimSizes(t.Context(), t.TempDir()))
}

func TestTouch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	assert.False(t, touch(path))
	fileAged(t, path, 48*time.Hour)
	require.True(t, touch(path))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), info.ModTime(), time.Minute)
}

func TestSizesGet_EmptyCopyIsMadeAgain(t *testing.T) {
	sizes := NewSizes(t.Context(), t.TempDir())
	photo := jpegOf(t, colorPhoto(900, 600))
	path, err := sizes.Get(t.Context(), SizeLarge, "photo", opener(photo))
	require.NoError(t, err)
	require.NoError(t, os.Truncate(path, 0))

	path, err = sizes.Get(t.Context(), SizeLarge, "photo", opener(photo))
	require.NoError(t, err)
	config, _ := readCopy(t, path)
	assert.Equal(t, 640, config.Width)
}

// pausedFile stops the decode, which is the second time the file is read from its
// start, until it is released.
type pausedFile struct {
	*bytes.Reader
	seeks     atomic.Int32
	reached   chan struct{}
	release   chan struct{}
	pauseOnce sync.Once
}

func (*pausedFile) Close() error { return nil }

func (p *pausedFile) Read(b []byte) (int, error) {
	// The header and the profile are read first, each followed by a seek to the start.
	if p.seeks.Load() >= 3 {
		p.pauseOnce.Do(func() {
			close(p.reached)
			<-p.release
		})
	}
	return p.Reader.Read(b)
}

func (p *pausedFile) Seek(offset int64, whence int) (int64, error) {
	if offset == 0 && whence == io.SeekStart {
		p.seeks.Add(1)
	}
	return p.Reader.Seek(offset, whence)
}

func TestSizesGet_PhotoOpenedAgainJoinsItsDecode(t *testing.T) {
	sizes := NewSizes(t.Context(), t.TempDir())
	file := &pausedFile{Reader: bytes.NewReader(jpegOf(t, colorPhoto(900, 600))), reached: make(chan struct{}), release: make(chan struct{})}
	var opened atomic.Int32
	open := func() (io.ReadSeekCloser, error) {
		opened.Add(1)
		return file, nil
	}

	ctx, cancel := context.WithCancel(t.Context())
	left := make(chan error)
	go func() {
		_, err := sizes.Get(ctx, SizeLarge, "photo", open)
		left <- err
	}()
	<-file.reached
	cancel()
	require.ErrorIs(t, <-left, context.Canceled)

	again := make(chan error)
	go func() {
		_, err := sizes.Get(t.Context(), SizeLarge, "photo", open)
		again <- err
	}()
	require.Eventually(t, func() bool { return waiting(sizes) == 1 }, 5*time.Second, time.Millisecond)
	close(file.release)
	require.NoError(t, <-again)
	assert.Equal(t, int32(1), opened.Load())
}
