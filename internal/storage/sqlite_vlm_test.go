package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveAndGetVLMScore(t *testing.T) {
	store := newTestStore(t)

	score := VLMScoreRow{
		PhotoPath:     "/photos/test.jpg",
		FolderPath:    "/photos",
		Aesthetic:     0.85,
		Composition:   0.72,
		Expression:    0.60,
		TechnicalQual: 0.90,
		SceneType:     "portrait",
		Issues:        `["slight blur"]`,
		Explanation:   "Good portrait with minor blur.",
		TokensUsed:    256,
		ModelName:     "gemma-4",
		ModelVariant:  "4b",
		Backend:       "mlx",
		PromptVersion: 1,
		ScoredAt:      "2026-04-09T10:00:00Z",
	}

	if err := store.SaveVLMScore(actor(store), score); err != nil {
		t.Fatalf("SaveVLMScore failed: %v", err)
	}

	got, err := store.GetVLMScore("/photos/test.jpg")
	if err != nil {
		t.Fatalf("GetVLMScore failed: %v", err)
	}
	if got == nil {
		t.Fatal("GetVLMScore returned nil")
	}
	if got.Aesthetic != 0.85 {
		t.Errorf("Aesthetic = %f, want 0.85", got.Aesthetic)
	}
	if got.Composition != 0.72 {
		t.Errorf("Composition = %f, want 0.72", got.Composition)
	}
	if got.SceneType != "portrait" {
		t.Errorf("SceneType = %q, want \"portrait\"", got.SceneType)
	}
	if got.Issues != `["slight blur"]` {
		t.Errorf("Issues = %q, want [\"slight blur\"]", got.Issues)
	}
	if got.TokensUsed != 256 {
		t.Errorf("TokensUsed = %d, want 256", got.TokensUsed)
	}
	if got.ModelName != "gemma-4" {
		t.Errorf("ModelName = %q, want \"gemma-4\"", got.ModelName)
	}
	if got.PromptVersion != 1 {
		t.Errorf("PromptVersion = %d, want 1", got.PromptVersion)
	}
}

func TestSaveVLMScoreUpsert(t *testing.T) {
	store := newTestStore(t)

	first := VLMScoreRow{
		PhotoPath:     "/photos/upsert.jpg",
		FolderPath:    "/photos",
		Aesthetic:     0.50,
		PromptVersion: 1,
		ScoredAt:      "2026-04-09T10:00:00Z",
	}
	if err := store.SaveVLMScore(actor(store), first); err != nil {
		t.Fatalf("first SaveVLMScore failed: %v", err)
	}

	second := VLMScoreRow{
		PhotoPath:     "/photos/upsert.jpg",
		FolderPath:    "/photos",
		Aesthetic:     0.95,
		PromptVersion: 2,
		ScoredAt:      "2026-04-09T11:00:00Z",
	}
	if err := store.SaveVLMScore(actor(store), second); err != nil {
		t.Fatalf("second SaveVLMScore failed: %v", err)
	}

	got, err := store.GetVLMScore("/photos/upsert.jpg")
	if err != nil {
		t.Fatalf("GetVLMScore failed: %v", err)
	}
	if got == nil {
		t.Fatal("GetVLMScore returned nil")
	}
	if got.Aesthetic != 0.95 {
		t.Errorf("Aesthetic = %f, want 0.95 (upsert should overwrite)", got.Aesthetic)
	}
	if got.PromptVersion != 2 {
		t.Errorf("PromptVersion = %d, want 2", got.PromptVersion)
	}
}

func TestGetVLMScoresForFolder(t *testing.T) {
	store := newTestStore(t)

	folder := "/photos/vacation"
	paths := []string{"/photos/vacation/a.jpg", "/photos/vacation/b.jpg", "/photos/vacation/c.jpg"}
	for i, p := range paths {
		score := VLMScoreRow{
			PhotoPath:     p,
			FolderPath:    folder,
			Aesthetic:     float64(i) * 0.1,
			PromptVersion: 1,
			ScoredAt:      "2026-04-09T10:00:00Z",
		}
		if err := store.SaveVLMScore(actor(store), score); err != nil {
			t.Fatalf("SaveVLMScore(%s) failed: %v", p, err)
		}
	}

	// Also save one in a different folder — should not appear.
	if err := store.SaveVLMScore(actor(store), VLMScoreRow{
		PhotoPath:  "/photos/other/x.jpg",
		FolderPath: "/photos/other",
		ScoredAt:   "2026-04-09T10:00:00Z",
	}); err != nil {
		t.Fatalf("SaveVLMScore other failed: %v", err)
	}

	scores, err := store.GetVLMScoresForFolder(folder)
	if err != nil {
		t.Fatalf("GetVLMScoresForFolder failed: %v", err)
	}
	if len(scores) != 3 {
		t.Errorf("got %d scores, want 3", len(scores))
	}
}

func TestGetVLMScoreNotFound(t *testing.T) {
	store := newTestStore(t)

	got, err := store.GetVLMScore("/nonexistent/photo.jpg")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil for missing photo, got %+v", got)
	}
}

// "Analyze again" removes what the local engine made (#116: its descriptions
// used to survive) and keeps what a provider was paid for, marked as outdated.
func TestOutdateAIData(t *testing.T) {
	const folder, other = "/photos/vacation", "/photos/other"
	local := LocalDescriptions{Backends: []string{"llamacpp"}, Models: []string{"local-model"}}

	for name, forgetPeople := range map[string]bool{"people kept": false, "people forgotten": true} {
		t.Run(name, func(t *testing.T) {
			store := newTestStore(t)
			for _, dir := range []string{folder, other} {
				require.NoError(t, store.SaveAIScore(actor(store), &AIScore{PhotoPath: dir + "/a.jpg", Provider: "onnx"}))
				_, err := store.SaveFaceDetection(actor(store), &FaceDetection{PhotoPath: dir + "/a.jpg"})
				require.NoError(t, err)
				_, err = store.SaveFaceCluster(actor(store), &FaceCluster{FolderPath: dir, Label: "Person 1", PhotoCount: 1})
				require.NoError(t, err)
				for file, backend := range map[string]string{"a.jpg": "llamacpp", "b.jpg": "openai"} {
					require.NoError(t, store.SaveVLMScore(actor(store), VLMScoreRow{
						PhotoPath: dir + "/" + file, FolderPath: dir, Backend: backend, PromptVersion: 2,
					}))
				}
				for label, model := range map[string]string{"local": "local-model", "paid": "remote-model"} {
					require.NoError(t, store.SaveVLMRanking(actor(store), VLMRankingGroupRow{
						FolderPath: dir, GroupLabel: label, ModelName: model, PromptVersion: 2,
						Rankings: []VLMRankingRow{{PhotoPath: dir + "/a.jpg", Rank: 1}},
					}))
				}
			}
			paid, err := store.CountPaidDescriptions(local)
			require.NoError(t, err)
			assert.Equal(t, 2, paid)

			require.NoError(t, store.OutdateAIData(actor(store), folder, forgetPeople, local))

			score, err := store.GetAIScore(folder + "/a.jpg")
			require.NoError(t, err)
			require.NotNil(t, score)
			assert.Empty(t, score.Provider)

			descriptions, err := store.GetVLMScoresForFolder(folder)
			require.NoError(t, err)
			require.Len(t, descriptions, 1)
			assert.Equal(t, "openai", descriptions[0].Backend)
			assert.Zero(t, descriptions[0].PromptVersion)

			rankings, err := store.GetVLMRankingsForFolder(folder)
			require.NoError(t, err)
			require.Len(t, rankings, 1)
			assert.Equal(t, "remote-model", rankings[0].ModelName)
			assert.Zero(t, rankings[0].PromptVersion)
			assert.Len(t, rankings[0].Rankings, 1)

			want := 1
			if forgetPeople {
				want = 0
			}
			people, err := store.GetFaceClusters(folder)
			require.NoError(t, err)
			assert.Len(t, people, want)
			faces, err := store.GetFaceDetections(folder + "/a.jpg")
			require.NoError(t, err)
			assert.Len(t, faces, want)

			// The other folder is untouched.
			score, err = store.GetAIScore(other + "/a.jpg")
			require.NoError(t, err)
			assert.Equal(t, "onnx", score.Provider)
			descriptions, err = store.GetVLMScoresForFolder(other)
			require.NoError(t, err)
			assert.Len(t, descriptions, 2)
			people, err = store.GetFaceClusters(other)
			require.NoError(t, err)
			assert.Len(t, people, 1)
		})
	}
}

func TestDeleteVLMDataForFolder(t *testing.T) {
	store := newTestStore(t)

	folder := "/photos/delete-me"
	if err := store.SaveVLMScore(actor(store), VLMScoreRow{
		PhotoPath:  "/photos/delete-me/photo.jpg",
		FolderPath: folder,
		ScoredAt:   "2026-04-09T10:00:00Z",
	}); err != nil {
		t.Fatalf("SaveVLMScore failed: %v", err)
	}

	if err := store.DeleteVLMDataForFolder(actor(store), folder); err != nil {
		t.Fatalf("DeleteVLMDataForFolder failed: %v", err)
	}

	scores, err := store.GetVLMScoresForFolder(folder)
	if err != nil {
		t.Fatalf("GetVLMScoresForFolder after delete failed: %v", err)
	}
	if len(scores) != 0 {
		t.Errorf("expected 0 scores after delete, got %d", len(scores))
	}

	got, err := store.GetVLMScore("/photos/delete-me/photo.jpg")
	if err != nil {
		t.Fatalf("GetVLMScore after delete failed: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil after delete, got %+v", got)
	}
}

func TestGetStaleVLMFolders(t *testing.T) {
	store := newTestStore(t)

	// Folder with prompt_version=1 (stale relative to version 2).
	if err := store.SaveVLMScore(actor(store), VLMScoreRow{
		PhotoPath:     "/photos/old/photo.jpg",
		FolderPath:    "/photos/old",
		PromptVersion: 1,
		ScoredAt:      "2026-04-09T10:00:00Z",
	}); err != nil {
		t.Fatalf("SaveVLMScore(old) failed: %v", err)
	}

	// Folder with prompt_version=2 (current) AND empty hash — fresh.
	if err := store.SaveVLMScore(actor(store), VLMScoreRow{
		PhotoPath:     "/photos/new/photo.jpg",
		FolderPath:    "/photos/new",
		PromptVersion: 2,
		ScoredAt:      "2026-04-09T10:00:00Z",
	}); err != nil {
		t.Fatalf("SaveVLMScore(new) failed: %v", err)
	}

	// Folder with current prompt_version but mismatched custom-instructions hash.
	if err := store.SaveVLMScore(actor(store), VLMScoreRow{
		PhotoPath:              "/photos/customised/photo.jpg",
		FolderPath:             "/photos/customised",
		PromptVersion:          2,
		CustomInstructionsHash: "abc123def4567890",
		ScoredAt:               "2026-04-09T10:00:00Z",
	}); err != nil {
		t.Fatalf("SaveVLMScore(customised) failed: %v", err)
	}

	// Current hash is empty — folders with mismatching hash OR older version are stale.
	stale, err := store.GetStaleVLMFolders(2, "")
	if err != nil {
		t.Fatalf("GetStaleVLMFolders failed: %v", err)
	}
	if len(stale) != 2 {
		t.Fatalf("expected 2 stale folders, got %d: %v", len(stale), stale)
	}
	wantStale := map[string]bool{"/photos/old": false, "/photos/customised": false}
	for _, f := range stale {
		if _, ok := wantStale[f]; !ok {
			t.Errorf("unexpected stale folder %q", f)
			continue
		}
		wantStale[f] = true
	}
	for f, found := range wantStale {
		if !found {
			t.Errorf("expected %q in stale set, missing", f)
		}
	}
}

func TestSaveAndGetVLMRanking(t *testing.T) {
	store := newTestStore(t)

	group := VLMRankingGroupRow{
		FolderPath:    "/photos/burst",
		GroupLabel:    "burst-001",
		PhotoCount:    3,
		Explanation:   "Best burst selected.",
		ModelName:     "gemma-4",
		PromptVersion: 1,
		Rankings: []VLMRankingRow{
			{PhotoPath: "/photos/burst/a.jpg", Rank: 1, RelativeScore: 0.95, Notes: "sharpest", TokensUsed: 100},
			{PhotoPath: "/photos/burst/b.jpg", Rank: 2, RelativeScore: 0.80, Notes: "good", TokensUsed: 100},
			{PhotoPath: "/photos/burst/c.jpg", Rank: 3, RelativeScore: 0.65, Notes: "acceptable", TokensUsed: 100},
		},
	}

	if err := store.SaveVLMRanking(actor(store), group); err != nil {
		t.Fatalf("SaveVLMRanking failed: %v", err)
	}

	groups, err := store.GetVLMRankingsForFolder("/photos/burst")
	if err != nil {
		t.Fatalf("GetVLMRankingsForFolder failed: %v", err)
	}
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	got := groups[0]
	if got.GroupLabel != "burst-001" {
		t.Errorf("GroupLabel = %q, want \"burst-001\"", got.GroupLabel)
	}
	if got.PhotoCount != 3 {
		t.Errorf("PhotoCount = %d, want 3", got.PhotoCount)
	}
	if len(got.Rankings) != 3 {
		t.Fatalf("expected 3 rankings, got %d", len(got.Rankings))
	}
	if got.Rankings[0].PhotoPath != "/photos/burst/a.jpg" {
		t.Errorf("Rankings[0].PhotoPath = %q, want \"/photos/burst/a.jpg\"", got.Rankings[0].PhotoPath)
	}
	if got.Rankings[0].Rank != 1 {
		t.Errorf("Rankings[0].Rank = %d, want 1", got.Rankings[0].Rank)
	}
	if got.Rankings[0].RelativeScore != 0.95 {
		t.Errorf("Rankings[0].RelativeScore = %f, want 0.95", got.Rankings[0].RelativeScore)
	}
}

// TestGetVLMRankingsForFolderMultipleGroups asserts that several ranking
// groups with different photo counts and rank orderings round-trip through
// the rewritten LEFT JOIN query. Previously each group was fetched in its
// own follow-up query — this test is the contract that the aggregator
// behind the single JOIN produces the same shape.
func TestGetVLMRankingsForFolderMultipleGroups(t *testing.T) {
	store := newTestStore(t)

	folder := "/photos/event"

	// Group 1: three ranked photos, out-of-insertion order to exercise
	// the ORDER BY r.rank clause.
	group1 := VLMRankingGroupRow{
		FolderPath: folder, GroupLabel: "cluster-A", PhotoCount: 3,
		Explanation: "primary cluster", ModelName: "gemma-4", PromptVersion: 1,
		Rankings: []VLMRankingRow{
			{PhotoPath: folder + "/a3.jpg", Rank: 3, RelativeScore: 0.6, TokensUsed: 40},
			{PhotoPath: folder + "/a1.jpg", Rank: 1, RelativeScore: 0.9, Notes: "sharpest", TokensUsed: 50},
			{PhotoPath: folder + "/a2.jpg", Rank: 2, RelativeScore: 0.75, TokensUsed: 45},
		},
	}
	// Group 2: two ranked photos in a different cluster, same folder.
	group2 := VLMRankingGroupRow{
		FolderPath: folder, GroupLabel: "cluster-B", PhotoCount: 2,
		Explanation: "secondary cluster", ModelName: "gemma-4", PromptVersion: 1,
		Rankings: []VLMRankingRow{
			{PhotoPath: folder + "/b1.jpg", Rank: 1, RelativeScore: 0.85, Notes: "clean", TokensUsed: 40},
			{PhotoPath: folder + "/b2.jpg", Rank: 2, RelativeScore: 0.70, TokensUsed: 40},
		},
	}
	// Group in a different folder — must not appear in results.
	other := VLMRankingGroupRow{
		FolderPath: "/photos/other", GroupLabel: "cluster-X", PhotoCount: 1,
		Explanation: "noise", ModelName: "gemma-4", PromptVersion: 1,
		Rankings: []VLMRankingRow{
			{PhotoPath: "/photos/other/x1.jpg", Rank: 1, RelativeScore: 0.5, TokensUsed: 30},
		},
	}

	for _, g := range []VLMRankingGroupRow{group1, group2, other} {
		if err := store.SaveVLMRanking(actor(store), g); err != nil {
			t.Fatalf("SaveVLMRanking %s: %v", g.GroupLabel, err)
		}
	}

	got, err := store.GetVLMRankingsForFolder(folder)
	if err != nil {
		t.Fatalf("GetVLMRankingsForFolder: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 groups, got %d (%v)", len(got), got)
	}

	byLabel := map[string]VLMRankingGroupRow{}
	for _, g := range got {
		byLabel[g.GroupLabel] = g
	}

	a := byLabel["cluster-A"]
	if len(a.Rankings) != 3 {
		t.Fatalf("cluster-A: expected 3 rankings, got %d", len(a.Rankings))
	}
	for i, want := range []int{1, 2, 3} {
		if a.Rankings[i].Rank != want {
			t.Errorf("cluster-A rankings[%d].Rank = %d, want %d (ORDER BY rank lost)",
				i, a.Rankings[i].Rank, want)
		}
	}
	if a.Rankings[0].Notes != "sharpest" {
		t.Errorf("cluster-A rankings[0].Notes = %q, want \"sharpest\"", a.Rankings[0].Notes)
	}

	b := byLabel["cluster-B"]
	if len(b.Rankings) != 2 {
		t.Fatalf("cluster-B: expected 2 rankings, got %d", len(b.Rankings))
	}
	if b.Rankings[0].PhotoPath != folder+"/b1.jpg" {
		t.Errorf("cluster-B rankings[0].PhotoPath = %q, want %q",
			b.Rankings[0].PhotoPath, folder+"/b1.jpg")
	}
}

// TestGetVLMRankingsForFolderEmptyGroup covers the LEFT JOIN edge case: a
// group row with no matching ranking rows produces one tuple with NULL
// ranking columns. The aggregator must leave Rankings nil rather than
// appending a phantom zero-valued VLMRankingRow.
func TestGetVLMRankingsForFolderEmptyGroup(t *testing.T) {
	store := newTestStore(t)

	folder := "/photos/empty-group"
	// Insert the group row directly without any ranking rows so the
	// LEFT JOIN has to synthesize NULLs on the right side.
	store.mu.Lock()
	_, err := store.db.Exec(
		`INSERT INTO vlm_ranking_groups (folder_path, group_label, photo_count, explanation, model_name, prompt_version)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		folder, "orphan", 0, "seeded for edge-case test", "gemma-4", 1,
	)
	store.mu.Unlock()
	if err != nil {
		t.Fatalf("seed orphan group: %v", err)
	}

	got, err := store.GetVLMRankingsForFolder(folder)
	if err != nil {
		t.Fatalf("GetVLMRankingsForFolder: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 group, got %d", len(got))
	}
	if len(got[0].Rankings) != 0 {
		t.Errorf("empty group produced %d rankings, want 0 (LEFT JOIN NULL leaked)",
			len(got[0].Rankings))
	}
}

// TestGetVLMRankingsForFolderNoGroups asserts an empty result for a folder
// with no ranking groups at all — not an error, just a zero-length slice.
func TestGetVLMRankingsForFolderNoGroups(t *testing.T) {
	store := newTestStore(t)

	got, err := store.GetVLMRankingsForFolder("/no/such/folder")
	if err != nil {
		t.Fatalf("GetVLMRankingsForFolder: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected 0 groups, got %d", len(got))
	}
}

func TestRecordTokenUsage(t *testing.T) {
	store := newTestStore(t)

	usage := TokenUsageRow{
		Provider:     "mlx",
		FolderPath:   "/photos/vacation",
		Stage:        "stage4",
		TokensInput:  512,
		TokensOutput: 128,
		PhotoCount:   10,
	}
	if err := store.RecordTokenUsage(usage); err != nil {
		t.Fatalf("RecordTokenUsage failed: %v", err)
	}

	summaries, err := store.TokenUsageOfMonth(time.Now().Format("2006-01"))
	if err != nil {
		t.Fatalf("TokenUsageOfMonth failed: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("expected 1 summary, got %d", len(summaries))
	}
	s := summaries[0]
	if s.Provider != "mlx" {
		t.Errorf("Provider = %q, want \"mlx\"", s.Provider)
	}
	if s.TotalInput != 512 {
		t.Errorf("TotalInput = %d, want 512", s.TotalInput)
	}
	if s.TotalOutput != 128 {
		t.Errorf("TotalOutput = %d, want 128", s.TotalOutput)
	}
	if s.TotalPhotos != 10 {
		t.Errorf("TotalPhotos = %d, want 10", s.TotalPhotos)
	}
}
