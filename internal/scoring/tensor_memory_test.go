package scoring

import (
	"context"
	"os"
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/shota3506/onnxruntime-purego/onnxruntime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A tensor is a window onto Go memory that native code reads. While the tensor
// lives, the collector must not take that memory, even though Go no longer uses
// it: inference read freed memory, which ended the app on Windows.
func TestONNXRuntime_RealDownloadTensorKeepsItsData(t *testing.T) {
	if os.Getenv("CULLSNAP_TEST_DOWNLOADS") == "" {
		t.Skip("set CULLSNAP_TEST_DOWNLOADS=1 to test real downloads")
	}
	// Not t.TempDir: a loaded library is not reliably removable.
	cacheDir, err := os.MkdirTemp("", "cullsnap-ort-*")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(cacheDir) })
	libPath, err := ProvisionONNXRuntime(context.Background(), cacheDir)
	require.NoError(t, err)
	rt, err := onnxruntime.NewRuntime(libPath, 23)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, rt.Close()) })

	const size = 1 << 20
	filled := func(value float32) []float32 {
		data := make([]float32, size)
		for i := range data {
			data[i] = value
		}
		return data
	}
	// The caller keeps no reference to the data of this tensor.
	tensor, err := onnxruntime.NewTensorValue(rt, filled(7), []int64{size})
	require.NoError(t, err)
	defer tensor.Close()

	var others [][]float32
	for range 4 {
		runtime.GC()
		others = append(others, filled(-1))
	}
	debug.FreeOSMemory()

	held, _, err := onnxruntime.GetTensorData[float32](tensor)
	require.NoError(t, err)
	require.Len(t, held, size)
	assert.Equal(t, filled(7), held)
	runtime.KeepAlive(others)
}
