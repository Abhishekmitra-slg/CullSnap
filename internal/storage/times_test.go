package storage

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Released versions wrote these in time zones without an abbreviation. A zone of
// its own makes the test fail the same way on a machine in any time zone.
func TestTimesOfZonesWithoutAbbreviationAreReadAsStored(t *testing.T) {
	want := time.Date(2026, 3, 4, 5, 6, 7, 800000000, time.UTC)
	tests := map[string]string{
		"Nepal":                  "2026-03-04 10:51:07.8 +0545 +0545",
		"Iran":                   "2026-03-04 08:36:07.8 +0330 +0330",
		"Marquesas":              "2026-03-03 19:36:07.8 -0930 -0930",
		"with a monotonic clock": "2026-03-04 10:51:07.8 +0545 +0545 m=+0.012345678",
		"with an abbreviation":   "2026-03-04 10:36:07.8 +0530 IST",
	}
	for name, stored := range tests {
		t.Run(name, func(t *testing.T) {
			store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			for _, query := range []string{
				`INSERT INTO ai_scores (photo_path, overall_score, face_count, provider, scored_at) VALUES ('/p/a.jpg', 0.5, 0, 'local', ?)`,
				`INSERT INTO cloud_mirrors (provider_id, album_id, album_title, local_path, synced_at) VALUES ('p', 'a', 't', '/p', ?)`,
				`INSERT INTO cloud_media_meta (local_path, remote_id, provider_id, remote_updated_at) VALUES ('/p/a.jpg', 'r', 'p', ?)`,
			} {
				_, err := store.db.Exec(query, stored)
				require.NoError(t, err)
			}

			score, err := store.GetAIScore("/p/a.jpg")
			require.NoError(t, err)
			assert.True(t, want.Equal(score.ScoredAt), score.ScoredAt)
			scores, err := store.GetAIScoresForFolder("/p")
			require.NoError(t, err)
			require.Len(t, scores, 1)
			assert.True(t, want.Equal(scores[0].ScoredAt))
			mirror, err := store.GetCloudMirror("p", "a")
			require.NoError(t, err)
			assert.True(t, want.Equal(mirror.SyncedAt))
			mirrors, err := store.ListCloudMirrors()
			require.NoError(t, err)
			require.Len(t, mirrors, 1)
			assert.True(t, want.Equal(mirrors[0].SyncedAt))
			meta, err := store.GetCloudMediaMeta("/p/a.jpg")
			require.NoError(t, err)
			assert.True(t, want.Equal(meta.RemoteUpdatedAt))

			_, err = store.db.Exec(`INSERT INTO rejected (path, rejected_at) VALUES ('/p/a.jpg', ?)`, stored)
			require.NoError(t, err)
			rejectedAt, err := store.RejectedAt("/p/a.jpg")
			require.NoError(t, err)
			assert.True(t, want.Equal(rejectedAt), rejectedAt)

			// Reading changes nothing. CAST keeps the driver from converting.
			var after string
			require.NoError(t, store.db.QueryRow(`SELECT CAST(scored_at AS TEXT) FROM ai_scores`).Scan(&after))
			assert.Equal(t, stored, after)
		})
	}
}

func TestStoredTimeRefusesWhatIsNoTime(t *testing.T) {
	var at time.Time
	for _, value := range []any{nil, "yesterday", "2026-03-04", int64(1)} {
		assert.Error(t, storedTime{&at}.Scan(value), "%v", value)
	}
}
