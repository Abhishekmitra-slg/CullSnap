package image

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// portraitRAW is a TIFF-based RAW with a landscape preview and orientation 6.
func portraitRAW(t *testing.T) []byte {
	t.Helper()
	var preview bytes.Buffer
	if err := jpeg.Encode(&preview, image.NewRGBA(image.Rect(0, 0, 600, 400)), nil); err != nil {
		t.Fatal(err)
	}
	const jpegAt = 64
	bo := binary.LittleEndian
	buf := make([]byte, jpegAt, jpegAt+preview.Len())
	copy(buf, "II")
	bo.PutUint16(buf[2:], 42)
	bo.PutUint32(buf[4:], 8)
	bo.PutUint16(buf[8:], 3)
	entry := func(at int, tag, typ uint16, value uint32) {
		bo.PutUint16(buf[at:], tag)
		bo.PutUint16(buf[at+2:], typ)
		bo.PutUint32(buf[at+4:], 1)
		bo.PutUint32(buf[at+8:], value)
	}
	entry(10, 0x0112, 3, 6)
	entry(22, 0x0201, 4, jpegAt)
	entry(34, 0x0202, 4, uint32(preview.Len()))
	return append(buf, preview.Bytes()...)
}

// A sideways thumbnail cached by an older build must not be shown again.
func TestGenerateThumbnail_ReplacesOldRAWThumbnail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "portrait.nef")
	if err := os.WriteFile(path, portraitRAW(t), 0o600); err != nil {
		t.Fatal(err)
	}
	modTime := time.Unix(1700000000, 0)
	tc := &ThumbCache{cacheDir: dir}

	// The name that older builds used.
	old := filepath.Join(dir, fmt.Sprintf("%x.jpg", md5.Sum(fmt.Appendf(nil, "%s_%d", path, modTime.UnixNano()))))
	if err := os.WriteFile(old, []byte("sideways"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := tc.GetCachedPath(path, modTime); got != "" {
		t.Fatalf("old thumbnail is still used: %s", got)
	}

	thumbPath, err := tc.GenerateThumbnail(path, modTime)
	if err != nil {
		t.Fatalf("GenerateThumbnail: %v", err)
	}
	f, err := os.Open(thumbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Height <= cfg.Width {
		t.Fatalf("thumbnail is %dx%d, want portrait", cfg.Width, cfg.Height)
	}
}
