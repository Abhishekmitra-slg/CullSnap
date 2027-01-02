package actions

import (
	"context"
	"cullsnap/internal/permission"
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// FolderParam is the parameter with which a program of the person's own names
// the folder of a call. An assistant has none: its folder is the conversation's.
const FolderParam = "folder"

// Placer is a Scope whose caller may name the folder of a call.
type Placer interface {
	// PlaceAt returns the folder to work on: folder, or the caller's own if it is
	// "". It refuses, with an *Error, a folder that the caller may not see.
	PlaceAt(ctx context.Context, folder string) (Place, error)
}

// InputFor returns the schema of the parameters as a kind of caller may give
// them, or nil for an action without a handler.
func (a *Action) InputFor(origin permission.Origin) *jsonschema.Schema {
	if a.in == nil || origin != permission.Connection || a.spec.Folder != AnyFolder {
		return a.in
	}
	in := a.in.CloneSchemas()
	if in.Properties == nil {
		in.Properties = map[string]*jsonschema.Schema{}
	}
	in.Properties[FolderParam] = &jsonschema.Schema{
		Type: "string",
		Description: "for connected programs: the full path of the folder to work on; " +
			"without it, the folder that CullSnap shows",
	}
	return in
}

// placeOf finds the folder of a call, and takes the folder parameter out of the
// arguments: handlers do not see it.
func placeOf(ctx context.Context, scope Scope, a *Action, raw []byte) (Place, []byte, error) {
	placer, ok := scope.(Placer)
	if !ok || a.spec.Folder != AnyFolder {
		return scope.Place(ctx), raw, nil
	}
	var folder string
	var arguments map[string]json.RawMessage
	// What is no object is left to the check of the parameters.
	if json.Unmarshal(raw, &arguments) == nil {
		if named, ok := arguments[FolderParam]; ok {
			if err := json.Unmarshal(named, &folder); err != nil || folder == "" {
				return Place{}, nil, Errorf(CodeInvalid, "folder is the full path of a folder")
			}
			delete(arguments, FolderParam)
			rest, err := json.Marshal(arguments)
			if err != nil {
				return Place{}, nil, fmt.Errorf("failed to write the arguments: %w", err)
			}
			raw = rest
		}
	}
	place, err := placer.PlaceAt(ctx, folder)
	if err != nil {
		return Place{}, nil, err
	}
	return place, raw, nil
}
