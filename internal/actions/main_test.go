package actions_test

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/permission"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheMainParameterIsOneOfTheParameters(t *testing.T) {
	type params struct {
		IDs []string `json:"ids"`
	}
	_, err := actions.NewList(actions.Define(actions.Spec{
		ID: "a.b", Title: "Title", Description: "Description", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone, Main: "photos",
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow)),
	}, func(context.Context, *actions.Call, params) (params, error) { return params{}, nil }))
	assert.ErrorContains(t, err, `"photos" is not one of its parameters`)
}
