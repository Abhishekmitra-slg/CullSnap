package storage

import (
	"cullsnap/internal/logger"
	"database/sql"
	"fmt"
)

// PromptToReplace stands for the prompt version of a description or ranking that
// the person asked to have made again and that has not been replaced yet. It is
// none of a prompt, and not 0, which rows from before prompt versions have.
const PromptToReplace = -1

// MarkDescriptionsToReplace marks the descriptions of the given files, and the
// rankings of the folder, to be made again. They stay to be seen until their
// replacement arrives, which writes the version of its own prompt. Earlier failed
// tries to describe these files are forgotten, or they would be left out later.
func (s *SQLiteStore) MarkDescriptionsToReplace(folderPath string, files []string) error {
	return s.inTransaction(func(tx *sql.Tx) error {
		for _, file := range files {
			if _, err := tx.Exec(`UPDATE vlm_scores SET prompt_version = ? WHERE photo_path = ?`, PromptToReplace, file); err != nil {
				return fmt.Errorf("failed to mark a description to be replaced: %w", err)
			}
			if _, err := tx.Exec(`UPDATE ai_scores SET describe_failures = 0 WHERE photo_path = ?`, file); err != nil {
				return fmt.Errorf("failed to forget the failed descriptions of a photo: %w", err)
			}
		}
		for _, query := range []string{
			`UPDATE vlm_rankings SET prompt_version = ? WHERE folder_path = ?`,
			`UPDATE vlm_ranking_groups SET prompt_version = ? WHERE folder_path = ?`,
		} {
			if _, err := tx.Exec(query, PromptToReplace, folderPath); err != nil {
				return fmt.Errorf("failed to mark rankings to be replaced: %w", err)
			}
		}
		logger.Log.Debug("storage: descriptions marked to be replaced", "files", len(files))
		return nil
	})
}

// KeepVLMRanking counts a ranking that was to be made again as made, with what
// was asked this time, because no better one came. Who made it stays as it was.
func (s *SQLiteStore) KeepVLMRanking(folderPath, groupLabel string, promptVersion int, instructionsHash string) error {
	return s.inTransaction(func(tx *sql.Tx) error {
		for _, query := range []string{
			`UPDATE vlm_rankings SET prompt_version = ?, custom_instructions_hash = ? WHERE folder_path = ? AND group_label = ?`,
			`UPDATE vlm_ranking_groups SET prompt_version = ?, custom_instructions_hash = ? WHERE folder_path = ? AND group_label = ?`,
		} {
			if _, err := tx.Exec(query, promptVersion, instructionsHash, folderPath, groupLabel); err != nil {
				return fmt.Errorf("failed to keep a ranking: %w", err)
			}
		}
		return nil
	})
}
