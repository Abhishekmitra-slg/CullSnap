// Package connection holds the types of a program of the person's own that they
// let into CullSnap, apart so that the database needs no package that listens.
package connection

import "time"

// Which folders a connection may work on. The two words are stored; a list that
// the person picked is stored as JSON.
const (
	FolderShown   = "shown"  // the folder CullSnap shows, the start
	FoldersOpened = "opened" // every folder the person has opened in CullSnap
)

// Connection is one program the person let in. Its secret is not here: CullSnap
// keeps only the hash, so that a copy of the database lets nobody in.
type Connection struct {
	ID             string // "c" and six characters
	Name           string // the person's, for cards and the record
	Program        string // "claude-code", "script"
	SecretSHA256   string
	Enabled        bool // false while paused
	Folders        string
	PeopleNames    bool
	ConsentVersion int
	AddedByUs      bool   // CullSnap wrote the entry into the program's settings
	EntryName      string // under which name
	CreatedAt      time.Time
	LastUsed       time.Time // zero: never
}
