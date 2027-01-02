package app

import (
	"context"
	"cullsnap/internal/storage"
	"cullsnap/internal/trace"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlainCell(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "DSC_1.jpg": "DSC_1.jpg", "=1+1": "'=1+1", "+a": "'+a", "-a": "'-a", "@a": "'@a",
		"\ta": "'\ta", "\na": "'\na", "\ra": "'\ra",
		" =1": "' =1", "\u00a0=1": "'\u00a0=1", "\r=1": "'\r=1",
		"＝1": "'＝1", "＋a": "'＋a", "－a": "'－a", "＠a": "'＠a",
		"a;=1+1": "a;'=1+1", "a; @b;c": "a;' @b;c", "a\t=1": "a\t'=1", ";=1": ";'=1",
		"a;b - c": "a;b - c", "Shoot - day 2": "Shoot - day 2",
	} {
		assert.Equal(t, want, plainCell(in), "%q", in)
	}
}

func TestRecordCellsNeverClaimAnUnrecordedMarkForThePerson(t *testing.T) {
	cells := recordCells(&storage.RecordRow{
		Action: "flag", Value: "none", Was: "pick", By: trace.Source{Kind: trace.KindPerson},
	})
	assert.Equal(t, "not recorded", cells[6])
	assert.Equal(t, "person", cells[9])
}

func TestWriteAIRecord(t *testing.T) {
	f := newCloudApp(t, 2)
	f.samePerson()
	dir := t.TempDir()

	path := filepath.Join(dir, "record.csv")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
	require.NoError(t, f.a.writeAIRecord(context.Background(), path))
	file, err := os.Open(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	rows, err := csv.NewReader(file).ReadAll()
	require.NoError(t, err)
	require.Greater(t, len(rows), 1)
	assert.Equal(t, "time_utc", rows[0][0])
	var scored []string
	for _, row := range rows[1:] {
		if row[3] == "scored" {
			scored = append(scored, row[1])
		}
	}
	assert.Contains(t, scored, filepath.Join(f.folder, "1.png"))

	// Nothing but a .csv file is ever replaced.
	photo := filepath.Join(f.folder, "1.png")
	before, err := os.ReadFile(photo)
	require.NoError(t, err)
	require.Error(t, f.a.writeAIRecord(context.Background(), photo))
	after, err := os.ReadFile(photo)
	require.NoError(t, err)
	assert.Equal(t, before, after)

	// A copy that fails leaves the file there was, and nothing beside it.
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
	require.Error(t, f.a.writeAIRecord(stopped, path))
	kept, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "old", string(kept))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestClearAIRecordKeepsTheResults(t *testing.T) {
	f := newCloudApp(t, 2)
	f.samePerson()
	before, err := f.a.store.RecordRows(0, exportPage)
	require.NoError(t, err)
	require.NotEmpty(t, before)
	scores, err := f.a.GetAIResults(f.folder)
	require.NoError(t, err)

	require.NoError(t, f.a.ClearAIRecord())

	rows, err := f.a.store.RecordRows(0, exportPage)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, string(trace.ActionRecordCleared), rows[0].Action)
	assert.Equal(t, trace.KindPerson, rows[0].By.Kind)
	after, err := f.a.GetAIResults(f.folder)
	require.NoError(t, err)
	assert.Equal(t, scores, after)
}
