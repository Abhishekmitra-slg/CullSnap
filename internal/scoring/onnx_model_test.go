//go:build !windows

package scoring

import (
	"cullsnap/internal/provision"
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/shota3506/onnxruntime-purego/onnxruntime"
	"github.com/stretchr/testify/require"
)

// loadedModel returns a model that is in memory. The empty session stands for the real
// one, which needs ONNX Runtime and a model file.
func loadedModel() *onnxModel {
	return &onnxModel{usable: true, session: &onnxruntime.Session{}}
}

// TestOnnxModel_UnloadWaitsForUsers verifies that a model is never freed under a call
// that uses it, which would crash the app.
func TestOnnxModel_UnloadWaitsForUsers(t *testing.T) {
	m := loadedModel()
	for range 2 {
		_, session, err := m.acquire(nil, "test")
		require.NoError(t, err)
		require.NotNil(t, session)
	}

	m.unload()
	require.Error(t, m.close(), "close must not free a model in use")
	m.release()
	require.NotNil(t, m.session, "one call still uses the model")
	m.release()
	require.Nil(t, m.session, "the last user frees the model")
	require.True(t, m.available(), "an unloaded model can be loaded again")
}

// TestOnnxModel_NewWorkKeepsModel verifies that an analysis that starts while another
// one ends does not have to load the model again for every photo.
func TestOnnxModel_NewWorkKeepsModel(t *testing.T) {
	m := loadedModel()
	_, _, err := m.acquire(nil, "test")
	require.NoError(t, err)
	m.unload()
	_, _, err = m.acquire(nil, "test")
	require.NoError(t, err)
	m.release()
	m.release()
	require.NotNil(t, m.session)
}

func TestOnnxModel_NotUsable(t *testing.T) {
	m := &onnxModel{}
	_, _, err := m.acquire(nil, "test")
	require.Error(t, err)
	m.unload()
	require.NoError(t, m.close())
	require.False(t, m.available())
}

// TestTrimNativeHeap verifies that the function of the C library is found and can be
// called. Linux systems without glibc have no such function.
func TestTrimNativeHeap(t *testing.T) {
	if maps, err := os.ReadFile("/proc/self/maps"); runtime.GOOS == "linux" && (err != nil || strings.Contains(string(maps), "musl")) {
		t.Skip("needs glibc")
	}
	require.NoError(t, trimNativeHeap())
}

// TestOnnxModel_DamagedFile verifies that the file is checked at every load, because it
// can change while the model is not in memory. All photos of the analysis must fail, and
// only then is the model unavailable, which makes the app ask for a new download.
func TestOnnxModel_DamagedFile(t *testing.T) {
	for name, tt := range map[string]struct {
		write bool
		want  error
	}{
		"changed": {write: true, want: provision.ErrChecksumMismatch},
		"deleted": {want: fs.ErrNotExist},
	} {
		t.Run(name, func(t *testing.T) {
			models, err := NewModelManager(t.TempDir())
			require.NoError(t, err)
			models.Register(ModelSpec{Name: "test", Filename: "test.onnx", SHA256: strings.Repeat("a", 64)})
			if tt.write {
				require.NoError(t, os.WriteFile(models.ModelPath("test"), []byte("changed"), 0o600))
			}

			m := loadedModel()
			m.unload()
			for range 2 {
				_, _, err = m.acquire(models, "test")
				require.ErrorIs(t, err, tt.want)
				require.True(t, m.available())
			}
			m.unload()
			require.False(t, m.available())
		})
	}
}

// TestOnnxModel_PassingFailure verifies that a model whose file is fine is tried again in
// the next analysis, for example after memory ran out.
func TestOnnxModel_PassingFailure(t *testing.T) {
	m := &onnxModel{usable: true, loadErr: errors.New("out of memory")}
	_, _, err := m.acquire(nil, "test")
	require.Error(t, err)
	m.unload()
	require.True(t, m.available())
	require.NoError(t, m.loadErr)
}
