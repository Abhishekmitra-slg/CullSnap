package provision

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToFile(t *testing.T) {
	sum := sha256.Sum256([]byte("content"))
	good := hex.EncodeToString(sum[:])
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/file" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("content"))
	}))
	defer web.Close()

	tests := []struct {
		name, path, digest, want string
		limit                    int64
	}{
		{"right", "/file", good, "", 7},
		{"other content", "/file", hex.EncodeToString(make([]byte, 32)), "checksum mismatch", 7},
		{"too large", "/file", good, "larger than", 6},
		{"missing", "/none", good, "404", 7},
		{"no digest", "/file", "", "no valid digest", 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "out")
			received := 0
			err := ToFile(context.Background(), web.Client(), path, Download{
				URL: web.URL + tt.path, Digest: tt.digest, Hash: sha256.New, Limit: tt.limit,
				Received: func(n int) { received += n },
			})
			if tt.want != "" {
				require.ErrorContains(t, err, tt.want)
				assert.NoFileExists(t, path)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 7, received)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, "content", string(data))
		})
	}
}

func TestToFileKeepsAnExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	require.NoError(t, os.WriteFile(path, []byte("mine"), 0o600))
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer web.Close()
	err := ToFile(context.Background(), web.Client(), path, Download{
		URL: web.URL, Digest: hex.EncodeToString(make([]byte, 32)), Hash: sha256.New,
	})
	require.Error(t, err)
	assert.FileExists(t, path)
}
