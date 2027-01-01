package app

import (
	"cullsnap/internal/vlm"
	"testing"
)

const testVLMModel = "gemma-4-e2b-it"

// newVLMTestApp is an app with a description engine that has no model yet.
func newVLMTestApp(t *testing.T) *App {
	t.Helper()
	store, err := newTestStore(t)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	a := NewApp(store)
	a.work.Start(t.Context(), nil)
	a.engine.Use(vlm.NewManager(vlm.DefaultManagerConfig(), nil), vlm.HardwareProfile{})
	return a
}
