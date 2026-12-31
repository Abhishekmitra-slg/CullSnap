//go:build windows

package toolserver

// checkPrivate has nothing to check on Windows: the runtime and temporary folders
// lie in the user's profile, whose access rights they inherit.
func checkPrivate(string) error { return nil }

// restrictSocket has nothing to do on Windows, where file modes mean nothing.
func restrictSocket(string) error { return nil }
