package raw

import (
	"cullsnap/internal/logger"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"testing"
)

func writeRAW(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A RAW file can come from anywhere, so broken values must give an error and
// never stop the app.
func TestExtractTIFFPreview_MalformedTagValues(t *testing.T) {
	bo := binary.LittleEndian
	tests := []struct {
		name       string
		typ        uint16
		count, off uint32
	}{
		{"LONG count overflows to 4 bytes", 4, 0x40000001, 0},
		{"SHORT count overflows to 2 bytes", 3, 0x80000001, 0},
		{"unknown type count overflows", 99, 0x40000001, 0},
		{"RATIONAL count overflows", 5, 0x20000001, 0},
		{"ASCII read as LONG", 2, 64, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := make([]byte, 128)
			writeTIFFHeader(buf, bo, tiffMagic, 8)
			bo.PutUint16(buf[8:], 1)
			writeIFDEntry(buf[10:], bo, tagStripOffsets, tt.typ, tt.count, tt.off)
			if _, err := extractTIFFPreview(writeRAW(t, "bad.nef", buf), nil); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

// Running out of stack ends the process and cannot be recovered.
func TestExtractCR3Preview_DeeplyNestedBoxes(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(1 << 20))

	const depth = 20_000
	buf := make([]byte, depth*8+16)
	for i := 0; i < depth; i++ {
		binary.BigEndian.PutUint32(buf[i*8:], uint32(len(buf)-i*8))
		copy(buf[i*8+4:], "moov")
	}
	if _, err := extractCR3Preview(writeRAW(t, "bad.cr3", buf), false, nil); err == nil {
		t.Error("expected an error")
	}
}

// Thumbnails are made in background goroutines, where a panic ends the app.
func TestExtractPreview_PanicBecomesError(t *testing.T) {
	path := writeRAW(t, "photo.nef", make([]byte, 16))
	old := logger.Log
	logger.Log = nil // any log call now panics
	defer func() { logger.Log = old }()

	if data, err := ExtractPreview(path); err == nil || data != nil {
		t.Errorf("got %d bytes and error %v, want only an error", len(data), err)
	}
}

func TestExtractTIFFPreview_RepeatedTagsUseLittleMemory(t *testing.T) {
	const entries, values = 5000, 50000
	order := binary.LittleEndian
	data := order.AppendUint32([]byte("II*\x00"), 8)
	data = order.AppendUint16(data, entries)
	for i := 0; i < entries; i++ {
		data = order.AppendUint16(data, tagStripOffsets)
		data = order.AppendUint16(data, 1) // BYTE
		data = order.AppendUint32(data, values)
		data = order.AppendUint32(data, 8)
	}
	data = order.AppendUint32(data, 0)
	path := filepath.Join(t.TempDir(), "repeated.nef")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _ = extractTIFFPreview(path, nil)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 4<<20 {
		t.Errorf("%d byte file used %d bytes", len(data), used)
	}
}
