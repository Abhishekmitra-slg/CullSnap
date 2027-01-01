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
// replacement arrives, which writes the version of its own prompt.
func (s *SQLiteStore) MarkDescriptionsToReplace(folderPath string, files []string) error {
	return s.inTransaction(func(tx *sql.Tx) error {
		for _, file := range files {
			if _, err := tx.Exec(`UPDATE vlm_scores SET prompt_version = ? WHERE photo_path = ?`, PromptToReplace, file); err != nil {
				return fmt.Errorf("failed to mark a description to be replaced: %w", err)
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
