//go:build linux || darwin

package device

import (
	"path/filepath"
	"testing"
)

func TestGphoto2Staging(t *testing.T) {
	root := t.TempDir()
	imports := filepath.Join(root, "imports")
	dest := filepath.Join(imports, "camera")
	tests := []struct {
		name    string
		staging string
		wantErr bool
	}{
		{name: "cache folder", staging: filepath.Join(root, "cache", "import-staging")},
		{name: "not set", staging: "", wantErr: true},
		{name: "relative", staging: "staging", wantErr: true},
		{name: "in the device's folder", staging: dest, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := gphoto2Staging(tt.staging, dest)
			if (err != nil) != tt.wantErr {
				t.Fatalf("gphoto2Staging = %q, %v; want error %v", got, err, tt.wantErr)
			}
			// Only a folder of its own is ever emptied, never the one passed in.
			if err == nil && got != filepath.Join(tt.staging, gphoto2StagingName) {
				t.Errorf("gphoto2Staging = %q", got)
			}
		})
	}
}
