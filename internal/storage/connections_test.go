package storage

import (
	"cullsnap/internal/connection"
	"cullsnap/internal/permission"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnectionsAndTheirPermissions(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	made := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	first := connection.Connection{
		ID: "caaaaaa", Name: "Nightly script", Program: "script", SecretSHA256: "hash",
		Enabled: true, Folders: connection.FolderShown, ConsentVersion: 1, CreatedAt: made,
	}
	second := first
	second.ID, second.Name = "cbbbbbb", "Claude Code"
	require.NoError(t, store.AddConnection(&first))
	require.NoError(t, store.AddConnection(&second))
	assert.Error(t, store.AddConnection(&first), "an id is used once")

	require.NoError(t, store.SetConnectionEnabled(first.ID, false))
	require.NoError(t, store.TouchConnection(first.ID, made.Add(time.Hour)))
	assert.ErrorIs(t, store.SetConnectionEnabled("cmissing", true), ErrNoConnection)

	all, err := store.Connections()
	require.NoError(t, err)
	want := first
	want.Enabled, want.LastUsed = false, made.Add(time.Hour)
	assert.Equal(t, []connection.Connection{want, second}, all)

	rule := permission.Rule{
		Origin: permission.Connection, CallerID: first.ID, Group: permission.Move, Value: permission.Allow,
		Folder: "/photos", MaxFiles: 200, MaxPerDay: 1000, Until: made.Add(30 * 24 * time.Hour),
	}
	require.NoError(t, store.SetPermissionRule(&rule))
	rule.MaxFiles = 100
	require.NoError(t, store.SetPermissionRule(&rule))
	other := permission.Rule{Origin: permission.Connection, CallerID: second.ID, Group: permission.Marks, Value: permission.Allow}
	require.NoError(t, store.SetPermissionRule(&other))

	rules, err := store.PermissionRules(permission.Connection, first.ID)
	require.NoError(t, err)
	assert.Equal(t, []permission.Rule{rule}, rules)

	require.NoError(t, store.RemoveConnection(first.ID))
	rules, err = store.PermissionRules(permission.Connection, first.ID)
	require.NoError(t, err)
	assert.Empty(t, rules)
	all, err = store.Connections()
	require.NoError(t, err)
	assert.Equal(t, []connection.Connection{second}, all)
	rules, err = store.PermissionRules(permission.Connection, second.ID)
	require.NoError(t, err)
	assert.Equal(t, []permission.Rule{other}, rules, "another connection keeps its own")
}
