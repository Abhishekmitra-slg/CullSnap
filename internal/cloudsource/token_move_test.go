package cloudsource

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

// signIn saves a token in dir's encrypted files, as without a keychain.
func signIn(t *testing.T, dir, provider, access string) {
	t.Helper()
	data := mustMarshal(t, &oauth2.Token{AccessToken: access})
	require.NoError(t, NewTokenStore(dir).saveEncrypted(provider, data))
}

func assertSignedIn(t *testing.T, dir, provider, access string) {
	t.Helper()
	got, err := NewTokenStore(dir).loadEncrypted(provider)
	require.NoError(t, err)
	assert.Equal(t, access, got.AccessToken)
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(to), 0o700))
	require.NoError(t, os.WriteFile(to, data, 0o600))
}

func dirs(t *testing.T) (oldDir, newDir string) {
	t.Helper()
	root := t.TempDir()
	return filepath.Join(root, "cache", "cloud"), filepath.Join(root, "config", "tokens")
}

func TestMoveTokens(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, oldDir, "google_drive", "a")
	signIn(t, oldDir, "other", "b")
	album := filepath.Join(oldDir, "google_drive", "album", "photo.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(album), 0o700))
	require.NoError(t, os.WriteFile(album, []byte("x"), 0o600))

	got, err := MoveTokens(oldDir, newDir)
	require.NoError(t, err)

	assert.Equal(t, newDir, got)
	assertSignedIn(t, newDir, "google_drive", "a")
	assertSignedIn(t, newDir, "other", "b")
	assert.Equal(t, []string{"google_drive"}, files(t, oldDir), "only the albums stay")
	assert.FileExists(t, album)
	assert.ElementsMatch(t, []string{".key", "google_drive.enc", "other.enc"}, files(t, newDir))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(newDir)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
		for _, name := range files(t, newDir) {
			info, err := os.Stat(filepath.Join(newDir, name))
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), name)
		}
	}

	// A second start does nothing.
	got, err = MoveTokens(oldDir, newDir)
	require.NoError(t, err)
	assert.Equal(t, newDir, got)
	assertSignedIn(t, newDir, "google_drive", "a")
}

func TestMoveTokensNothingToMove(t *testing.T) {
	oldDir, newDir := dirs(t)
	got, err := MoveTokens(oldDir, newDir)
	require.NoError(t, err)
	assert.Equal(t, newDir, got)
	assert.NoDirExists(t, newDir)
}

// A move that stopped before it wrote the new key runs again, and must not bring
// back a token that was signed out of meanwhile.
func TestMoveTokensAfterInterruptedCopy(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, oldDir, "google_drive", "a")
	signIn(t, oldDir, "other", "b")
	copyFile(t, filepath.Join(oldDir, "other.enc"), filepath.Join(newDir, "other.enc"))
	require.NoError(t, os.Remove(filepath.Join(oldDir, "other.enc")))

	_, err := MoveTokens(oldDir, newDir)
	require.NoError(t, err)

	assertSignedIn(t, newDir, "google_drive", "a")
	assert.NoFileExists(t, filepath.Join(newDir, "other.enc"))
}

func TestMoveTokensRemovesLeftovers(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, oldDir, "google_drive", "a")
	copyFile(t, filepath.Join(oldDir, ".key"), filepath.Join(newDir, ".key"))

	_, err := MoveTokens(oldDir, newDir)
	require.NoError(t, err)
	assert.Empty(t, files(t, oldDir))
}

// Tokens that an earlier version saved after the move have their own key. They do
// not replace the current ones.
func TestMoveTokensKeepsAnotherKey(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, oldDir, "google_drive", "older version")
	signIn(t, newDir, "google_drive", "current")

	got, err := MoveTokens(oldDir, newDir)
	require.NoError(t, err)

	assert.Equal(t, newDir, got)
	assertSignedIn(t, newDir, "google_drive", "current")
	assertSignedIn(t, oldDir, "google_drive", "older version")
}

func TestMoveTokensFailureKeepsOldFolder(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, oldDir, "google_drive", "a")
	require.NoError(t, os.MkdirAll(filepath.Dir(newDir), 0o700))
	require.NoError(t, os.WriteFile(newDir, []byte("in the way"), 0o600))

	got, err := MoveTokens(oldDir, newDir)

	assert.Error(t, err)
	assert.Equal(t, oldDir, got)
	assertSignedIn(t, oldDir, "google_drive", "a")
}

func TestMoveTokensSameFolder(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, oldDir, "google_drive", "a")
	require.NoError(t, os.MkdirAll(filepath.Dir(newDir), 0o700))
	if err := os.Symlink(oldDir, newDir); err != nil {
		t.Skip("cannot create links:", err)
	}

	_, err := MoveTokens(oldDir, newDir)
	require.NoError(t, err)
	assertSignedIn(t, oldDir, "google_drive", "a")
}

func TestKeyIsOnlyCreatedBySave(t *testing.T) {
	dir := t.TempDir()
	store := NewTokenStore(dir)
	_, err := store.loadEncrypted("google_drive")
	assert.Error(t, err)
	assert.Empty(t, files(t, dir))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "google_drive.enc"), []byte("x"), 0o600))
	_, err = store.loadEncrypted("google_drive")
	assert.Error(t, err)
	assert.NoFileExists(t, filepath.Join(dir, ".key"))
}

func TestSaveKeepsAKeyItCannotRead(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, ".key")
	require.NoError(t, os.Mkdir(key, 0o700)) // reading a folder fails on every system
	err := NewTokenStore(dir).saveEncrypted("google_drive", []byte("{}"))
	assert.Error(t, err)
	assert.DirExists(t, key)
}

func TestSaveReplacesADamagedKey(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".key"), []byte("short"), 0o600))
	signIn(t, dir, "google_drive", "a")
	assertSignedIn(t, dir, "google_drive", "a")
}

// Once the new folder has its key, a broken old one must not sign the user out.
func TestMoveTokensIgnoresABrokenOldFolderAfterTheMove(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, newDir, "google_drive", "a")
	require.NoError(t, os.MkdirAll(filepath.Join(oldDir, ".key"), 0o700)) // reading a folder fails

	got, err := MoveTokens(oldDir, newDir)

	require.NoError(t, err)
	assert.Equal(t, newDir, got)
}

func TestUnfinishedFilesAreRemoved(t *testing.T) {
	oldDir, newDir := dirs(t)
	signIn(t, oldDir, "google_drive", "a")
	require.NoError(t, os.WriteFile(filepath.Join(oldDir, ".new-1"), []byte("x"), 0o600))

	_, err := MoveTokens(oldDir, newDir)
	require.NoError(t, err)
	assert.Empty(t, files(t, oldDir))

	require.NoError(t, os.WriteFile(filepath.Join(newDir, ".new-2"), []byte("x"), 0o600))
	require.NoError(t, NewTokenStore(newDir).Delete("google_drive"))
	assert.Equal(t, []string{".key"}, files(t, newDir))
}

// A folder that cannot be written to the disk never leads back to the old one
// once the new one has its key.
func TestMoveTokensSyncFailure(t *testing.T) {
	tests := []struct {
		name    string
		failAt  int
		usesNew bool
	}{
		{"before the key", 1, false},
		{"the new folder, after the key", 2, true},
		{"its parent, after the key", 3, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			real := syncDir
			t.Cleanup(func() { syncDir = real })
			calls := 0
			syncDir = func(dir string) error {
				if calls++; calls == tt.failAt {
					return errors.New("disk error")
				}
				return real(dir)
			}
			oldDir, newDir := dirs(t)
			signIn(t, oldDir, "google_drive", "a")

			got, err := MoveTokens(oldDir, newDir)

			assertSignedIn(t, oldDir, "google_drive", "a")
			if !tt.usesNew {
				assert.Error(t, err)
				assert.Equal(t, oldDir, got)
				assert.NoFileExists(t, filepath.Join(newDir, ".key"))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, newDir, got)
			assertSignedIn(t, newDir, "google_drive", "a")
		})
	}
}
