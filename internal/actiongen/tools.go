package actiongen

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/permission"
	"encoding/json"
	"fmt"
	"strings"
)

// toolFile is the golden file of the tools. A reviewer sees in its changes what
// a new or changed action opens, and CI compares it with the one on main.
type toolFile struct {
	Version int         `json:"version"`
	Tools   []toolEntry `json:"tools"`
}

type toolEntry struct {
	Name        string           `json:"name"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Effect      actions.Effect   `json:"effect"`
	Group       permission.Group `json:"group"`
	Folder      actions.Folder   `json:"folder"`
	Undo        actions.Undo     `json:"undo"`
	Assistant   rangeEntry       `json:"assistant"`
	Connection  rangeEntry       `json:"connection"`
	// Available is false for an action that is declared and has no handler yet,
	// so no caller is offered it and it has no parameters to keep.
	Available  bool          `json:"available"`
	Hints      actions.Hints `json:"hints"`
	Parameters any           `json:"parameters,omitempty"`
	Result     any           `json:"result,omitempty"`
}

type rangeEntry struct {
	Start string `json:"start"`
	Most  string `json:"most"`
}

func entryRange(r permission.Range) rangeEntry {
	word := func(v permission.Value) string {
		if v == permission.Deny {
			return "deny"
		}
		return string(v)
	}
	return rangeEntry{Start: word(r.Start), Most: word(r.Most)}
}

// toolsFile writes every action that may be opened to somebody.
func toolsFile(all []*actions.Action) ([]byte, error) {
	file := toolFile{Version: actions.ToolsVersion}
	for _, a := range all {
		if !a.IsOpen() {
			continue
		}
		spec := a.Spec()
		entry := toolEntry{
			Name: a.ToolName(), Title: spec.Title, Description: spec.Description,
			Effect: spec.Effect, Group: spec.Group, Folder: spec.Folder, Undo: spec.Undo,
			Assistant:  entryRange(a.Operation(permission.Assistant).Range),
			Connection: entryRange(a.Operation(permission.Connection).Range),
			Available:  a.Ready(), Hints: a.Hints(),
		}
		if in, out := a.Schemas(); in != nil {
			var err error
			if entry.Parameters, err = sortedKeys(in); err != nil {
				return nil, fmt.Errorf("%s: %w", a.ID(), err)
			}
			if entry.Result, err = sortedKeys(out); err != nil {
				return nil, fmt.Errorf("%s: %w", a.ID(), err)
			}
		}
		file.Tools = append(file.Tools, entry)
	}
	var b strings.Builder
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(file); err != nil {
		return nil, fmt.Errorf("failed to write the tools: %w", err)
	}
	return []byte(b.String()), nil
}

// sortedKeys returns a value as plain maps, which are written with their keys in
// order, whatever order the library that made the value would use.
func sortedKeys(v any) (any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to write a schema: %w", err)
	}
	var plain any
	if err := json.Unmarshal(data, &plain); err != nil {
		return nil, fmt.Errorf("failed to read a schema: %w", err)
	}
	return plain, nil
}
