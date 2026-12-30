package app

import (
	"cullsnap/internal/cloudsource"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const tokenLockWait = 5 * time.Second

// tokenDir returns the folder for sign-in tokens, and first moves those that an
// earlier version left in oldDir, in the cache. It runs before anything loads one.
func (a *App) tokenDir(oldDir string) string {
	// An App without folders from main, as in tests, must not move real files.
	if a.Paths == (paths.Layout{}) {
		return oldDir
	}
	dir := a.Paths.Tokens()
	// The settings can come from a copy of a real database, and then name the real
	// cache. A redirected app must not touch it.
	if dataDir := os.Getenv(paths.DataDirEnv); dataDir != "" {
		if inside, err := imports.Contains(dataDir, oldDir); err != nil || !inside {
			logger.Log.Info("Not moving sign-in tokens from outside the data folder", "dataDir", dataDir)
			return dir
		}
	}
	// Two windows that start together would delete each other's copies.
	unlock, err := a.lockTokens()
	if err != nil {
		logger.Log.Warn("Not moving sign-in tokens until the next start", "error", err)
		// The other window has finished if the new folder has its key.
		if _, err := os.Stat(filepath.Join(dir, ".key")); err == nil {
			return dir
		}
		return oldDir
	}
	defer unlock()
	dir, err = cloudsource.MoveTokens(oldDir, dir)
	if err != nil {
		logger.Log.Warn("Sign-in tokens stay in the cache until the next start", "error", err)
	}
	return dir
}

// lockTokens waits for another window to finish moving the tokens, which takes
// moments.
func (a *App) lockTokens() (func(), error) {
	path := filepath.Join(a.Paths.Config, "tokens-move.lock")
	deadline := time.Now().Add(tokenLockWait)
	for {
		unlock, err := imports.LockFile(path)
		if !errors.Is(err, imports.ErrBusy) || time.Now().After(deadline) {
			return unlock, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}
