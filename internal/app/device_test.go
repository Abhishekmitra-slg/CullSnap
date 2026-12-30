package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestGetImportStats(t *testing.T) {
	tests := []struct {
		name      string
		files     map[string]string // path below imports/ -> content
		wantTotal int64
		wantStats map[string]int64
	}{
		{
			name:      "missing folder",
			wantStats: map[string]int64{},
		},
		{
			name: "two devices with nested files",
			files: map[string]string{
				"phone/a.jpg":             "12345",
				"phone/2024/01/b.heic":    "123",
				"camera/DCIM/100/c.cr3":   "1234567",
				"camera/DCIM/101/d.mov":   "12",
				"loose-file-to-skip.json": "ignored",
			},
			wantTotal: 17,
			wantStats: map[string]int64{"phone": 8, "camera": 9},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cacheDir := t.TempDir()
			importDir := filepath.Join(cacheDir, "imports")
			for name, content := range tt.files {
				path := filepath.Join(importDir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatalf("write: %v", err)
				}
			}

			a := &App{}
			a.settings.current.Store(&AppConfig{CacheDir: cacheDir})
			got, err := a.GetImportStats()
			if err != nil {
				t.Fatalf("GetImportStats: %v", err)
			}

			wantPaths := map[string]string{}
			for serial := range tt.wantStats {
				wantPaths[serial] = filepath.Join(importDir, serial)
			}
			if got.TotalBytes != tt.wantTotal {
				t.Errorf("TotalBytes = %d, want %d", got.TotalBytes, tt.wantTotal)
			}
			if !reflect.DeepEqual(got.DeviceStats, tt.wantStats) {
				t.Errorf("DeviceStats = %v, want %v", got.DeviceStats, tt.wantStats)
			}
			if !reflect.DeepEqual(got.DevicePaths, wantPaths) {
				t.Errorf("DevicePaths = %v, want %v", got.DevicePaths, wantPaths)
			}
		})
	}
}
