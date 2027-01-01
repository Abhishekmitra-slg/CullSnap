//go:build windows

package pipe

// checkFolder has nothing to check on Windows: the folders lie in the user's
// profile, whose access rights they inherit.
func checkFolder(string) error { return nil }
