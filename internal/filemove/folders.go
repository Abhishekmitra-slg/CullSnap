package filemove

// The subfolders that CullSnap moves photos into. The lists of photos leave them
// out, so their names are ones that people do not give their own folders.
const (
	DuplicatesFolder = "duplicates"
	RejectsFolder    = "CullSnap Rejects"
)

// IsOwnFolder reports whether a folder name is one that CullSnap moves photos into.
func IsOwnFolder(name string) bool {
	return IsFolder(name, DuplicatesFolder) || IsFolder(name, RejectsFolder)
}
