package app

import (
	"cullsnap/internal/exporting"
	"cullsnap/internal/model"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetExportPlace(t *testing.T) {
	a, _ := newRunningApp(t)

	place, err := a.GetExportPlace("", "Session")
	require.NoError(t, err)
	assert.Equal(t, exporting.Place{FreeBytes: -1}, place)

	dest := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dest, "Taken"), 0o700))
	place, err = a.GetExportPlace(dest, "Taken")
	require.NoError(t, err)
	assert.True(t, place.FolderExists)
	assert.Positive(t, place.FreeBytes)

	place, err = a.GetExportPlace(dest, "New")
	require.NoError(t, err)
	assert.False(t, place.FolderExists)
}

func TestAnExportRemembersItsDestination(t *testing.T) {
	a, _ := newRunningApp(t)
	source := filepath.Join(t.TempDir(), "a.jpg")
	require.NoError(t, os.WriteFile(source, []byte("x"), 0o600))
	dest := t.TempDir()

	_, err := a.ExportPhotos([]model.Photo{{Path: source}}, dest, "Session", testExportOptions)
	require.NoError(t, err)

	place, err := a.GetExportPlace("", "Session")
	require.NoError(t, err)
	assert.Equal(t, dest, place.Destination)
	assert.True(t, place.FolderExists)
}

// testExportOptions are the switches as they are at first.
var testExportOptions = model.ExportOptions{Sidecars: true, LiveVideo: true}

// An unplugged drive must not be replaced by a new folder of the same path.
func TestNoExportToADestinationThatIsGone(t *testing.T) {
	a, _ := newRunningApp(t)
	source := filepath.Join(t.TempDir(), "a.jpg")
	require.NoError(t, os.WriteFile(source, []byte("x"), 0o600))
	gone := filepath.Join(t.TempDir(), "usb")

	_, err := a.ExportPhotos([]model.Photo{{Path: source}}, gone, "Session", testExportOptions)

	require.ErrorContains(t, err, "can't be found")
	assert.NoDirExists(t, gone)
	place, err := a.GetExportPlace(gone, "Session")
	require.NoError(t, err)
	assert.Equal(t, exporting.Place{Destination: gone, FreeBytes: -1, Missing: true}, place)
}

func TestSetSettingChangesOnlyTheNamedValue(t *testing.T) {
	a, _ := newRunningApp(t)

	require.NoError(t, a.SetSetting("exportRAW", "true"))
	require.NoError(t, a.SetSetting("exportSidecars", "false"))

	cfg := a.config()
	assert.True(t, cfg.ExportRAW)
	assert.False(t, cfg.ExportSidecars)
	assert.True(t, cfg.ExportLiveVideo)
	saved, err := a.store.GetConfig("exportSidecars")
	require.NoError(t, err)
	assert.Equal(t, "false", saved)

	require.Error(t, a.SetSetting("exportRAW", "maybe"))
	require.Error(t, a.SetSetting("nonsense", "true"))
	assert.True(t, a.config().ExportRAW)
}
