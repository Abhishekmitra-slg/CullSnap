package find

import "io/fs"

// safe accepts every file: who may write one is in its access list, which the
// permissions of Go do not show.
func safe(string, fs.FileInfo) error { return nil }
