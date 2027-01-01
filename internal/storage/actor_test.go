package storage

import (
	"cullsnap/internal/logger"
	"cullsnap/internal/trace"
	"os"
	"path/filepath"
	"testing"
)

// TestMain gives every test the logger, also one that is run alone.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "storage-test")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// actor is who the tests' own writes are by.
func actor(store interface{ Person() (trace.By, error) }) trace.By {
	by, err := store.Person()
	if err != nil {
		panic(err)
	}
	return by
}
