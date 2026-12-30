package media

import (
	"cullsnap/internal/hiddenexec"
	"net/http"
	"path/filepath"
	"testing"
)

// Junctions and drives mounted as folders are not links for Go, but it cannot look
// through them everywhere either.
func TestServeHTTP_Junctions(t *testing.T) {
	server, root := newTestServer(t)
	junction := func(target, path string) {
		t.Helper()
		if out, err := hiddenexec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", path, target).CombinedOutput(); err != nil {
			t.Fatalf("failed to create junction: %v: %s", err, out)
		}
	}
	writeFile(t, filepath.Join(root, "Private", "b.jpg"))
	writeFile(t, filepath.Join(root, "Disk", "Album", "trip", "c.jpg"))
	junction(filepath.Join(root, "Private"), filepath.Join(root, "Photos", "folder"))
	junction(filepath.Join(root, "Disk"), filepath.Join(root, "Mounted"))
	server.AllowDirectory(filepath.Join(root, "Mounted", "Album"))

	tests := []struct {
		name, path string
		want       int
	}{
		{"open folder below a junction", `Mounted\Album\trip\c.jpg`, http.StatusOK},
		{"junction in an open folder, which the scanner does not enter", `Photos\folder\b.jpg`, http.StatusForbidden},
		{"parent of a junction", `Photos\folder\..\b.jpg`, http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := server.status(root + `\` + tt.path); got != tt.want {
				t.Errorf("got status %d, want %d", got, tt.want)
			}
		})
	}
}
