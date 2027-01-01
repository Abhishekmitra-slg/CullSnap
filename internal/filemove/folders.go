package filemove

// The subfolders CullSnap moves photos into. Photo lists leave them out, so the
// names are ones that people do not give their own folders.
const (
	DuplicatesFolder = "duplicates"
	RejectsFolder    = "CullSnap Rejects"
)

// IsOwnFolder reports whether name is a folder CullSnap moves photos into.
func IsOwnFolder(name string) bool {
	return IsFolder(name, DuplicatesFolder) || IsFolder(name, RejectsFolder)
}
