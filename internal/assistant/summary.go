package assistant

import (
	"cullsnap/internal/review"
	"cullsnap/internal/suggest"
)

// The states of a proposal.
const (
	proposalOpen      = "open"
	proposalApplied   = "applied"
	proposalDismissed = "dismissed"
	proposalOutdated  = "outdated"
	// proposalMarked has nothing to decide: the assistant set its marks itself,
	// and the person can take them back.
	proposalMarked    = "marked"
	proposalTakenBack = "taken_back"
)

// Summarize sums up a proposal as the window shows it. turn is 0 for one that no
// conversation has.
func Summarize(turn int, proposal *review.Proposal) ProposalEvent { return summary(turn, proposal) }

// Waits reports whether anything of the proposal is still to be decided.
func (e ProposalEvent) Waits() bool { return e.State == proposalOpen }

// summary counts a proposal for its card. What is still open is counted by what
// it would do; rows that are marked so already are not counted.
func summary(turn int, proposal *review.Proposal) ProposalEvent {
	event := ProposalEvent{Turn: turn, Run: proposal.Run}
	// A row marked otherwise since is not part of "apply all", and can still be
	// accepted: it keeps the proposal open.
	var open, dismissed, takenBack int
	for i := range proposal.Rows {
		row := &proposal.Rows[i]
		switch {
		case row.State == suggest.Applied:
			event.Applied++
			continue
		case row.State == suggest.Marked:
			event.Marked++
			continue
		case row.State == suggest.TakenBack:
			takenBack++
			continue
		case row.State == suggest.Dismissed:
			dismissed++
			continue
		case row.State != suggest.Open:
			continue
		}
		switch row.Status {
		case review.StatusDone, review.StatusGone:
			continue
		case review.StatusChanged:
			event.Changed++
			open++
			continue
		case review.StatusYours:
			event.Yours++
		}
		open++
		if row.SetFlag && row.FlagTo == "pick" {
			event.Picks++
		}
		if row.SetFlag && row.FlagTo == "reject" {
			event.Rejects++
		}
		if row.SetStars {
			event.Ratings++
		}
	}
	switch {
	case open > 0:
		event.State = proposalOpen
	case event.Applied > 0:
		event.State = proposalApplied
	case event.Marked > 0:
		event.State = proposalMarked
	case takenBack > 0:
		event.State = proposalTakenBack
	case dismissed > 0:
		event.State = proposalDismissed
	default:
		event.State = proposalOutdated
	}
	return event
}
