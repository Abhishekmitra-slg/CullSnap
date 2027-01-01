package app

import (
	cullImage "cullsnap/internal/image"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetSettingSavesEachSettingSoThatItLoadsAgain(t *testing.T) {
	tests := []struct{ key, value string }{
		{"autoUpdate", "off"},
		{"ratingsInXMP", "false"},
		{"aiScoringEnabled", "true"},
		{"keepAIEngineRunning", "true"},
		{"exportSidecars", "false"},
		{"exportLiveVideo", "false"},
		{"exportRAW", "true"},
		{"exportDatePrefix", "true"},
		{"maxCloudCacheMB", "2048"},
		{"maxConnections", "17"},
		{"thumbnailWorkers", "2"},
		{"scannerWorkers", "3"},
	}
	fields := map[string]int{}
	configType := reflect.TypeFor[AppConfig]()
	for i := range configType.NumField() {
		name, _, _ := strings.Cut(configType.Field(i).Tag.Get("json"), ",")
		fields[name] = i
	}

	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			a, _ := newRunningApp(t)
			a.settings.current.Store(a.loadOrInitConfig(""))

			require.NoError(t, a.SetSetting(test.key, test.value))

			field, known := fields[test.key]
			require.True(t, known, "not a name of AppConfig")
			loaded := reflect.ValueOf(*a.loadOrInitConfig("")).Field(field)
			assert.Equal(t, test.value, textOf(t, loaded))
			assert.Equal(t, test.value, textOf(t, reflect.ValueOf(*a.config()).Field(field)))
		})
	}
	// A setting without a row above is not tested.
	assert.Len(t, tests, len(appSettings)-1, "useNativeSips is only true on a Mac")
}

func textOf(t *testing.T, value reflect.Value) string {
	t.Helper()
	switch value.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(value.Bool())
	case reflect.Int:
		return strconv.FormatInt(value.Int(), 10)
	default:
		return value.String()
	}
}

func TestSetSettingRefusesWhatIsOutOfBounds(t *testing.T) {
	a, _ := newRunningApp(t)
	a.settings.current.Store(a.loadOrInitConfig(""))
	before := *a.config()

	for key, value := range map[string]string{
		"autoUpdate":      "sometimes",
		"maxConnections":  "9",
		"scannerWorkers":  "many",
		"maxCloudCacheMB": "0",
		"useNativeSips":   "maybe",
		"importsDir":      "/tmp/elsewhere",
	} {
		assert.Error(t, a.SetSetting(key, value), "%s = %q", key, value)
	}
	assert.Equal(t, before, *a.config())
}

func TestTwoSettingsChangedAtOnceBothSurvive(t *testing.T) {
	a, _ := newRunningApp(t)
	a.settings.current.Store(a.loadOrInitConfig(""))

	var wg sync.WaitGroup
	for key, value := range map[string]string{
		"exportRAW": "true", "exportSidecars": "false", "maxConnections": "33", "autoUpdate": "off",
	} {
		wg.Go(func() { assert.NoError(t, a.SetSetting(key, value)) })
	}
	wg.Wait()

	cfg := a.config()
	assert.True(t, cfg.ExportRAW)
	assert.False(t, cfg.ExportSidecars)
	assert.Equal(t, 33, cfg.MaxConnections)
	assert.Equal(t, "off", cfg.AutoUpdate)
}

func TestGetCacheSizesLeavesOutEarlierImports(t *testing.T) {
	a, _ := newRunningApp(t)
	layout, err := a.layout()
	require.NoError(t, err)
	write := func(path string, size int) {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, make([]byte, size), 0o600))
	}
	write(filepath.Join(layout.Thumbs(), "a.jpg"), 10)
	write(filepath.Join(layout.Thumbs(), "imports", "camera", "original.jpg"), 1000)
	write(filepath.Join(layout.Previews(), "b.jpg"), 7)

	sizes, err := a.GetCacheSizes()
	require.NoError(t, err)
	assert.Equal(t, CacheSizes{ThumbnailBytes: 10, PreviewBytes: 7}, sizes)
}

// The saved cache folder can differ from the default, such as after the data folder
// was moved.
func TestGetCacheSizesMeasuresTheFolderInUse(t *testing.T) {
	a, _ := newRunningApp(t)
	dir := t.TempDir()
	thumbs, err := cullImage.NewThumbCache(dir, false)
	require.NoError(t, err)
	a.thumbCache = thumbs
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.jpg"), make([]byte, 12), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "cloud"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cloud", "b.jpg"), make([]byte, 500), 0o600))

	sizes, err := a.GetCacheSizes()

	require.NoError(t, err)
	assert.Equal(t, int64(12), sizes.ThumbnailBytes)
}
