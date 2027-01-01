// Package trace keeps the record of who did what on a photo: the sources, their
// runs and the history. It knows no kind of AI's package, so that every one of
// them can be written down the same way.
//
// Every function takes the caller's transaction, so that a result and its line
// of history are stored together or not at all.
package trace

import (
	"database/sql"
	"errors"
	"fmt"
)

// Kind is what sort of maker a source is.
type Kind string

// The kinds of source.
const (
	KindOwn        Kind = "own"        // CullSnap's own models
	KindProvider   Kind = "provider"   // an AI provider with the person's key
	KindAssistant  Kind = "assistant"  // CullSnap's assistant or an agent
	KindConnection Kind = "connection" // a program the person connected
	KindPerson     Kind = "person"     // a key or click
	KindFile       Kind = "file"       // read from a file that another program wrote
)

// Source says who did something. Every sentence about where photos go is made
// from it. A new name or model is a new row, so that old history keeps the name
// that was shown then.
type Source struct {
	Kind Kind
	// Ref is the id of the provider, agent or connection.
	Ref   string
	Name  string
	Model string
	// SendsTo is the company that receives the photos, "" for nobody or where
	// it is not known, which the kind tells apart.
	SendsTo string
}

// By is who acts now. It comes from StartRun, Person or File. The zero value is
// refused: a write whose caller can't say who it is must not be recorded as
// anyone's.
type By struct{ source, run int64 }

// Source returns the id of the row in ai_sources.
func (b By) Source() int64 { return b.source }

// Run returns the id of the row in ai_runs, 0 for a key or click.
func (b By) Run() int64 { return b.run }

// ErrNoActor is returned for the zero By.
var ErrNoActor = errors.New("no one is named for this change")

// Check returns ErrNoActor for the zero By.
func (b By) Check() error {
	if b.source == 0 {
		return ErrNoActor
	}
	return nil
}

// Person returns the person at the window.
func Person(tx *sql.Tx) (By, error) {
	return bare(tx, KindPerson)
}

// CullSnap returns the app itself, for what it does that nobody asked for and no
// model did.
func CullSnap(tx *sql.Tx) (By, error) {
	id, err := sourceID(tx, Source{Kind: KindOwn, Name: "CullSnap"})
	if err != nil {
		return By{}, err
	}
	return By{source: id}, nil
}

// File returns what a file said, which somebody set in another program.
func File(tx *sql.Tx) (By, error) {
	return bare(tx, KindFile)
}

func bare(tx *sql.Tx, kind Kind) (By, error) {
	id, err := sourceID(tx, Source{Kind: kind})
	if err != nil {
		return By{}, err
	}
	return By{source: id}, nil
}

// sourceID returns the row of a source, and adds it if it is new.
func sourceID(tx *sql.Tx, s Source) (int64, error) {
	switch s.Kind {
	case KindOwn, KindProvider, KindAssistant, KindConnection, KindPerson, KindFile:
	default:
		return 0, fmt.Errorf("failed to name a source: unknown kind %q", s.Kind)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO ai_sources (kind, ref, name, model, sends_to) VALUES (?, ?, ?, ?, ?)`,
		string(s.Kind), s.Ref, s.Name, s.Model, s.SendsTo); err != nil {
		return 0, fmt.Errorf("failed to add a source: %w", err)
	}
	var id int64
	if err := tx.QueryRow(`SELECT id FROM ai_sources WHERE kind = ? AND ref = ? AND name = ? AND model = ? AND sends_to = ?`,
		string(s.Kind), s.Ref, s.Name, s.Model, s.SendsTo).Scan(&id); err != nil {
		return 0, fmt.Errorf("failed to read a source: %w", err)
	}
	return id, nil
}
