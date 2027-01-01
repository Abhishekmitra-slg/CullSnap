package pipe

import "regexp"

// The files below the configuration folder through which the app and `cullsnap`
// find each other.
const (
	Folder = "connections"
	// AddressFile says where the socket is.
	AddressFile  = "address"
	secretSuffix = ".secret"
)

// SecretFile is the name of the file with a connection's secret.
func SecretFile(id string) string { return id + secretSuffix }

// An id is part of a file's name, so one that does not look like this is not used.
var idPattern = regexp.MustCompile(`^c[a-z2-7]{6}$`)

// ValidID reports whether id can be a connection's.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Switch is the variable that has to be 1 while connections are not in the
// app's screens yet.
const Switch = "CULLSNAP_CONNECT"
