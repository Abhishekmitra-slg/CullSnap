package actions

import (
	"context"
	"fmt"
	"slices"
	"unicode/utf8"
)

// The tools that ask the person to take a step. None of them moves, copies or
// sends anything: the window opens the same dialog the person would, and the
// person decides there.

// maxExported is how many photos one export.request can name.
const maxExported = 500

type askParams struct {
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type exportParams struct {
	IDs    []string `json:"ids,omitempty" jsonschema:"ids of up to 500 photos; without them the picked ones"`
	Reason string   `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type paidParams struct {
	Scope  string `json:"scope,omitempty" jsonschema:"missing (without it), picked or all"`
	Reason string `json:"reason,omitempty" jsonschema:"why, in up to 200 characters, as the person will read it"`
}

type askResult struct {
	Status  string `json:"status" sees:"-"` // "waiting" for the person
	Request string `json:"request" sees:"-"`
	Photos  int    `json:"photos,omitempty" sees:"-"` // how many it is about
}

// ask puts the step before the person.
func ask(ctx context.Context, c *Call, step Ask) (askResult, error) {
	if utf8.RuneCountInString(step.Reason) > maxReasonRunes {
		return askResult{}, Errorf(CodeInvalid, "the reason has at most %d characters", maxReasonRunes)
	}
	desk, err := deskOf(c)
	if err != nil {
		return askResult{}, err
	}
	id, err := desk.Ask(ctx, c.Folder, step)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to ask the person: %w", err)
	}
	return askResult{Status: RequestWaiting, Request: id, Photos: step.Count}, nil
}

func (r reader) askMoveRejects(ctx context.Context, c *Call, p askParams) (askResult, error) {
	listing, err := r.library.Photos(ctx, c.Folder)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to list the photos: %w", err)
	}
	var files []string
	for i := range listing.Photos {
		if listing.Photos[i].Rejected {
			files = append(files, listing.Photos[i].Shown)
		}
	}
	if len(files) == 0 {
		return askResult{}, Errorf(CodeRefused, "no photo is rejected")
	}
	return ask(ctx, c, Ask{Kind: AskRejects, Files: files, Count: len(files), Reason: p.Reason})
}

func (r reader) askMoveSimilar(ctx context.Context, c *Call, p askParams) (askResult, error) {
	listing, err := r.library.Photos(ctx, c.Folder)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to list the photos: %w", err)
	}
	groups, err := r.library.Groups(ctx, c.Folder)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to read the similar shots: %w", err)
	}
	var files []string
	for i := range listing.Photos {
		if group, ok := groups[listing.Photos[i].Shown]; ok && !group.Keep {
			files = append(files, listing.Photos[i].Shown)
		}
	}
	if len(files) == 0 {
		return askResult{}, Errorf(CodeRefused, "there are no similar shots to move, search for them first")
	}
	return ask(ctx, c, Ask{Kind: AskSimilar, Files: files, Count: len(files), Reason: p.Reason})
}

func (r reader) askExport(ctx context.Context, c *Call, p exportParams) (askResult, error) {
	var files []string
	if len(p.IDs) > 0 {
		photos, err := r.named(ctx, c, p.IDs, maxExported)
		if err != nil {
			return askResult{}, err
		}
		for _, photo := range photos {
			files = append(files, photo.Shown)
		}
		slices.Sort(files)
		files = slices.Compact(files)
	} else {
		listing, err := r.library.Photos(ctx, c.Folder)
		if err != nil {
			return askResult{}, fmt.Errorf("failed to list the photos: %w", err)
		}
		for i := range listing.Photos {
			if listing.Photos[i].Picked {
				files = append(files, listing.Photos[i].Shown)
			}
		}
		if len(files) == 0 {
			return askResult{}, Errorf(CodeRefused, "no photo is picked, name the photos to export")
		}
	}
	return ask(ctx, c, Ask{Kind: AskExport, Files: files, Count: len(files), Reason: p.Reason})
}

func (r reader) askPaidAnalysis(ctx context.Context, c *Call, p paidParams) (askResult, error) {
	scope := p.Scope
	if scope == "" {
		scope = "missing"
	}
	if scope != "missing" && scope != "picked" && scope != "all" {
		return askResult{}, Errorf(CodeInvalid, "scope is missing, picked or all")
	}
	ready, err := r.library.PaidAnalysisReady(ctx)
	if err != nil {
		return askResult{}, fmt.Errorf("failed to read the chosen provider: %w", err)
	}
	if !ready {
		return askResult{}, Errorf(CodeRefused, "no provider is set up, analysis_start analyzes on this computer")
	}
	return ask(ctx, c, Ask{Kind: AskPaid, Scope: scope, Reason: p.Reason})
}
