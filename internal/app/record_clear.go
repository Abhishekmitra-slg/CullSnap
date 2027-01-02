package app

import "cullsnap/internal/logger"

// ClearAIRecord deletes the account of what was done to which photo, and by
// what. Marks, results and what they cost stay.
func (a *App) ClearAIRecord() (err error) {
	_, end, err := a.begin("clearing the record of AI")
	if err != nil {
		return err
	}
	defer end(&err)

	by, err := a.store.Person()
	if err != nil {
		return err
	}
	if err := a.store.ClearRecord(by); err != nil {
		return err
	}
	logger.Log.Debug("app: the record of AI was cleared")
	return nil
}
