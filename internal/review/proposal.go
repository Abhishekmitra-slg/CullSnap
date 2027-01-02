package review

import (
	"cullsnap/internal/suggest"
	"fmt"
	"os"
)

// How a suggestion stands against the photo as it is now (design-agents.md 10.1).
const (
	StatusFits    = "fits"    // accepted at first
	StatusYours   = "yours"   // it would change a mark the person made
	StatusDone    = "done"    // the photo is marked so already
	StatusChanged = "changed" // the person has marked it otherwise since
	StatusGone    = "gone"    // the file is missing or not the one looked at
)

// statusOf compares a suggestion with its file. It is done on every read, as
// marks and files change after a suggestion.
func statusOf(g *suggest.Suggestion) string {
	info, err := os.Stat(g.Path)
	if err != nil || info.Size() != g.Size || info.ModTime().UnixNano() != g.Modified {
		return StatusGone
	}
	return compare(g)
}

// compare is statusOf for a file that is unchanged.
func compare(g *suggest.Suggestion) string {
	flagDone := !g.SetFlag || g.Flag == g.FlagTo
	starsDone := !g.SetStars || g.Stars == g.StarsTo
	switch {
	case flagDone && starsDone:
		return StatusDone
	case !flagDone && g.Flag != g.FlagFrom, !starsDone && g.Stars != g.StarsFrom:
		return StatusChanged
	// A mark that would be replaced and that no assistant or program set by
	// itself counts as the person's: applied, read from a file or of no known
	// maker, it is not to be changed without them saying so.
	case !flagDone && g.Flag != flagNone && !g.FlagOwn, !starsDone && g.Stars != 0 && !g.StarsOwn:
		return StatusYours
	}
	return StatusFits
}

// Row is one file of a proposal as the window shows it.
type Row struct {
	Path     string `json:"path"`
	SetFlag  bool   `json:"setFlag"`
	FlagTo   string `json:"flagTo"`
	SetStars bool   `json:"setStars"`
	StarsTo  int    `json:"starsTo"`
	// Flag and Stars are the marks of the file now, which a change that applies
	// the row starts from.
	Flag   string `json:"flag"`
	Stars  int    `json:"stars"`
	Reason string `json:"reason"`
	Choice string `json:"choice"`
	State  string `json:"state"`
	Status string `json:"status"`
}

// Proposal is what one run suggested.
type Proposal struct {
	Run int64 `json:"run"`
	// Folder is the one the photos are in, which may not be the one shown.
	Folder string `json:"folder"`
	// By is the name of the assistant or program that suggested.
	By   string `json:"by"`
	Rows []Row  `json:"rows"`
}

// Proposal returns what a run suggested, compared with the photos as they are.
func (s *Service) Proposal(run int64) (*Proposal, error) {
	rows, err := s.store.SuggestionsOfRun(run)
	if err != nil {
		return nil, fmt.Errorf("failed to read a proposal: %w", err)
	}
	by, err := s.store.RunName(run)
	if err != nil {
		return nil, err
	}
	folder, err := s.store.RunFolder(run)
	if err != nil {
		return nil, err
	}
	proposal := &Proposal{Run: run, Folder: folder, By: by, Rows: make([]Row, 0, len(rows))}
	for i := range rows {
		g := &rows[i]
		proposal.Rows = append(proposal.Rows, Row{
			Path: g.Path, SetFlag: g.SetFlag, FlagTo: g.FlagTo, SetStars: g.SetStars, StarsTo: g.StarsTo,
			Flag: g.Flag, Stars: g.Stars, Reason: g.Reason, Choice: g.Choice, State: g.State, Status: statusOf(g),
		})
	}
	return proposal, nil
}

// Gone returns those of paths whose suggestion of this run is about a file that
// is missing or no longer the one that was looked at. Applying leaves them out.
// Only these files are read, as a folder can lie on a slow drive.
func (s *Service) Gone(run int64, paths []string) (map[string]bool, error) {
	rows, err := s.store.SuggestionsOfRun(run)
	if err != nil {
		return nil, fmt.Errorf("failed to read a proposal: %w", err)
	}
	asked := make(map[string]bool, len(paths))
	for _, path := range paths {
		asked[path] = true
	}
	gone := map[string]bool{}
	for i := range rows {
		if asked[rows[i].Path] && statusOf(&rows[i]) == StatusGone {
			gone[rows[i].Path] = true
		}
	}
	return gone, nil
}

// Applied tells the window that the person has applied rows of a run.
func (s *Service) Applied(run int64) { s.window.Suggested(run) }

// Open returns the runs of a folder that still have something to decide, the
// newest first.
func (s *Service) Open(dir string) ([]int64, error) {
	return s.store.OpenSuggestionRuns(dir)
}

// Choose keeps what the person has accepted or left out in the review so far.
func (s *Service) Choose(run int64, paths []string, choice string) error {
	return s.store.ChooseSuggestions(run, paths, choice)
}

// Dismiss records that the person wants none of what is left of a proposal.
func (s *Service) Dismiss(run int64) error {
	by, err := s.store.Person()
	if err != nil {
		return err
	}
	if err := s.store.DismissSuggestions(by, run); err != nil {
		return err
	}
	s.window.Suggested(run)
	return nil
}

// EndTurn writes the history of what the turn suggested.
func (s *Service) EndTurn(run int64) error {
	return s.store.SettleSuggestions(run)
}
