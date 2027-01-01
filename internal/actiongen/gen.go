// Package actiongen writes what follows from the list of actions: the golden
// file of the tools, the commands of `cullsnap` and the reference for people.
// Nothing about a tool is written by hand anywhere else. It is a package, and
// not only a program in tools/, so that its tests run with all the others.
package actiongen

import (
	"cullsnap/internal/actions"
	"fmt"
	"slices"
	"strings"
)

// The files that are generated, from the repository's root, with slashes.
const (
	ToolsPath     = "internal/actions/testdata/tools.json"
	CommandsPath  = "internal/connect/cli/commands_gen.go"
	ReferencePath = "docs/automation.md"
)

// declared stands for the library of the app. Only what the list declares is
// read here: no handler is ever run.
type declared struct{ actions.Library }

// List returns CullSnap's list with the schemas of every tool that has a handler.
func List() (*actions.List, error) {
	list, err := actions.Default(declared{})
	if err != nil {
		return nil, fmt.Errorf("failed to make the list of actions: %w", err)
	}
	return list, nil
}

// Files returns every generated file of a list, by path.
func Files(list *actions.List) (map[string][]byte, error) {
	sorted := list.All()
	slices.SortFunc(sorted, func(a, b *actions.Action) int { return strings.Compare(a.ID(), b.ID()) })

	commands, err := commandsOf(sorted)
	if err != nil {
		return nil, fmt.Errorf("failed to make the commands: %w", err)
	}
	tools, err := toolsFile(sorted)
	if err != nil {
		return nil, fmt.Errorf("failed to make %s: %w", ToolsPath, err)
	}
	source, err := commandsFile(commands)
	if err != nil {
		return nil, fmt.Errorf("failed to make %s: %w", CommandsPath, err)
	}
	return map[string][]byte{
		ToolsPath:     tools,
		CommandsPath:  source,
		ReferencePath: reference(sorted, commands),
	}, nil
}
