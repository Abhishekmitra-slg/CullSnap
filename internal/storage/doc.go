// Package storage is the SQLite database: settings, marks, scores, moves and the
// record of what was done. Its layout only ever grows, in numbered steps
// (upgrade_steps.go), because released versions must still open the file.
package storage
