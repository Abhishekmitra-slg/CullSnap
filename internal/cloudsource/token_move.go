package cloudsource

import (
	"bytes"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// syncDir is a variable so that tests can make it fail.
var syncDir = imports.SyncDir

const (
	tokenSuffix     = ".enc"
	temporaryPrefix = ".new-"
)

// MoveTokens moves the encrypted token files and their key from oldDir, where
// earlier versions kept them in the cache, to newDir. It returns the folder to use.
// That is oldDir, with an error, if the move failed, so that nobody is signed out;
// the next start tries again.
//
// The key is written to newDir last and marks the move as done. Old files are
// only removed after every copy has been read back.
func MoveTokens(oldDir, newDir string) (string, error) {
	// The new folder comes first: once it has a key, it holds the tokens, whatever
	// state the old one is in.
	newKey, newErr := os.ReadFile(filepath.Join(newDir, ".key"))
	oldKey, oldErr := os.ReadFile(filepath.Join(oldDir, ".key"))

	if newErr == nil && len(newKey) == keySize {
		// With the same key, the old files are what an interrupted move left behind.
		// With another one, an earlier version made them since, so they stay. If both
		// names lead to one folder, the "old" files are the only ones.
		if oldErr == nil && bytes.Equal(oldKey, newKey) && !sameDir(oldDir, newDir) {
			removeOldTokens(oldDir)
		}
		return newDir, nil
	}
	switch {
	case errors.Is(oldErr, fs.ErrNotExist):
		return newDir, nil // nothing to move; tokens without a key cannot be read
	case oldErr != nil:
		return oldDir, fmt.Errorf("token_store: read the old key: %w", oldErr)
	case sameDir(oldDir, newDir):
		return newDir, nil
	case newErr != nil && !errors.Is(newErr, fs.ErrNotExist):
		return oldDir, fmt.Errorf("token_store: read the new key: %w", newErr)
	case len(oldKey) != keySize:
		return newDir, nil // a damaged key decrypts nothing
	}

	if err := copyTokens(oldDir, newDir, oldKey); err != nil {
		return oldDir, fmt.Errorf("token_store: move the sign-in tokens: %w", err)
	}
	// The new folder has the key, so it is the one in use from here on. Returning
	// oldDir now would lose what is saved there: the next start removes it.
	if err := syncNewTokens(newDir); err != nil {
		logger.Log.Warn("token_store: the old token files stay until the next start", "error", err)
		return newDir, nil
	}
	removeOldTokens(oldDir)
	logger.Log.Info("token_store: moved the sign-in tokens out of the cache", "dir", newDir)
	return newDir, nil
}

// tokenFiles returns the names of the token files in dir.
func tokenFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), tokenSuffix) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func copyTokens(oldDir, newDir string, key []byte) error {
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(newDir, 0o700); err != nil { //nolint:gosec // a folder needs the execute bit
		return err
	}
	// An interrupted move can have left a token that the user has since signed out of.
	stale, err := tokenFiles(newDir)
	if err != nil {
		return err
	}
	for _, name := range stale {
		if err := os.Remove(filepath.Join(newDir, name)); err != nil {
			return err
		}
	}

	names, err := tokenFiles(oldDir)
	if err != nil {
		return err
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(oldDir, name))
		if err != nil {
			return err
		}
		if err := writeChecked(filepath.Join(newDir, name), data); err != nil {
			return err
		}
	}
	// The names have to reach the disk before the old files go: the tokens first,
	// then the key that says they are all there.
	if err := syncDir(newDir); err != nil {
		return err
	}
	return writeChecked(filepath.Join(newDir, ".key"), key)
}

// syncNewTokens writes the names of the new folder and its key to the disk.
func syncNewTokens(newDir string) error {
	if err := syncDir(newDir); err != nil {
		return err
	}
	return syncDir(filepath.Dir(newDir))
}

// writeChecked writes a private file and reads it back.
func writeChecked(path string, data []byte) error {
	if err := writePrivate(path, data); err != nil {
		return err
	}
	written, err := os.ReadFile(path)
	if err == nil && bytes.Equal(written, data) {
		return nil
	}
	_ = os.Remove(path)
	if err != nil {
		return fmt.Errorf("read back %s: %w", filepath.Base(path), err)
	}
	return fmt.Errorf("%s reads back differently", filepath.Base(path))
}

// removeOldTokens removes the token files, then the key. A failure only logs: the
// copies are in place, and the next start removes what is left.
func removeOldTokens(dir string) {
	removeTemporary(dir)
	names, err := tokenFiles(dir)
	if err != nil {
		logger.Log.Warn("token_store: cannot list the old token files", "dir", dir, "error", err)
		return
	}
	for _, name := range names {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			logger.Log.Warn("token_store: cannot remove an old token file", "file", name, "error", err)
			return // keep the key, so that the next start recognises the leftovers
		}
	}
	if err := os.Remove(filepath.Join(dir, ".key")); err != nil {
		logger.Log.Warn("token_store: cannot remove the old key", "dir", dir, "error", err)
	}
}

// removeTemporary removes what a write left behind if the app ended in the middle
// of it. Such a file can hold a token.
func removeTemporary(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logger.Log.Warn("token_store: cannot look for unfinished files", "dir", dir, "error", err)
		}
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), temporaryPrefix) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				logger.Log.Warn("token_store: cannot remove an unfinished file", "file", e.Name(), "error", err)
			}
		}
	}
}

func sameDir(a, b string) bool {
	ai, errA := os.Stat(a)
	bi, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ai, bi)
}
