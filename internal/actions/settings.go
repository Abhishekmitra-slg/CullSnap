package actions

//go:generate go run ../../tools/actiongen

// AskableSettings says for every setting of the window whether a caller may ask
// to change it. A test fails for a setting without an answer, so that a new one
// is never open by default.
func AskableSettings() map[string]bool {
	return map[string]bool{
		"ratingsInXMP":        true,
		"useNativeSips":       true,
		"aiScoringEnabled":    true,
		"keepAIEngineRunning": true,
		"exportSidecars":      true,
		"exportLiveVideo":     true,
		"exportRAW":           true,
		"exportDatePrefix":    true,
		// Decides whether security fixes arrive.
		"autoUpdate": false,
		// Lowering it deletes files.
		"maxCloudCacheMB": false,
		// They help no culling, and a bad value makes the app slow for no visible reason.
		"maxConnections":   false,
		"thumbnailWorkers": false,
		"scannerWorkers":   false,
	}
}
