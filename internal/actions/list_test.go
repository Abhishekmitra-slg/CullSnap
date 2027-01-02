package actions_test

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/app"
	"cullsnap/internal/permission"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This is what catches a new feature: a method of the window that is in no
// action, or in two, fails the build.
func TestEveryMethodOfAppIsInExactlyOneAction(t *testing.T) {
	list, err := actions.Default(nil)
	require.NoError(t, err) // NewList refuses a method that is in two actions

	listed := map[string]string{}
	for _, a := range list.All() {
		for _, method := range a.Spec().Methods {
			listed[method] = a.ID()
		}
	}
	appType := reflect.TypeOf(&app.App{})
	for i := range appType.NumMethod() {
		name := appType.Method(i).Name
		assert.Contains(t, listed, name, "give App.%s an action in internal/actions/list.go: open or Closed", name)
		delete(listed, name)
	}
	assert.Empty(t, listed, "these methods are not in App any more")
}

func TestGuardedAndDestructiveMethodsStayClosed(t *testing.T) {
	list, err := actions.Default(nil)
	require.NoError(t, err)
	mustBeClosed := []string{
		"ClearAIData", "ClearVLMData", "ClearAllVLMData", "ClearAllCache", "ResetAppConfig", "SaveAppConfig",
		"SetVLMCustomInstructions", "RestartForUpdate", "DownloadUpdate", "AuthenticateCloudSource",
		"ChooseImportsFolder", "MoveImports", "DeleteVLMModel",
		"SaveAIProviderKey", "AgreeToAIProvider", "UseAIProvider", "StartCloudRun", "ContinueCloudRun",
		"StartAssistant", "AskAssistant", "ContinueAssistant", "SignInAgent", "InstallAgent", "RemoveAgent", "EnableAgent", "AddFoundAgent", "AddCustomAgent",
	}
	closed := map[string]bool{}
	for _, a := range list.All() {
		for _, method := range a.Spec().Methods {
			closed[method] = !a.IsOpen()
		}
	}
	for _, method := range mustBeClosed {
		assert.True(t, closed[method], "%s must be closed", method)
	}
}

// No code of the list may reach keys, budgets, the spending of money or the
// deleting of data.
func TestNoCodeReachesWhatIsForbidden(t *testing.T) {
	forbiddenImports := []string{"cullsnap/internal/app", "cullsnap/internal/budget", "cullsnap/internal/secrets"}
	forbiddenNames := []string{"runTicket", "ClearAIData", "ClearVLMData", "ClearAllVLMData", "ResetAppConfig"}
	for _, dir := range []string{".", "../permission", "../agent/toolserver"} {
		files := 0
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, source, 0)
			if err != nil {
				return err
			}
			files++
			for _, imported := range file.Imports {
				assert.NotContains(t, forbiddenImports, strings.Trim(imported.Path.Value, `"`), path)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if ident, ok := n.(*ast.Ident); ok {
					assert.NotContains(t, forbiddenNames, ident.Name, path)
				}
				return true
			})
			return nil
		})
		require.NoError(t, err)
		assert.NotZero(t, files, dir)
	}
}

func TestPlannedActionsAreOfferedToNobody(t *testing.T) {
	list, err := actions.Default(nil)
	require.NoError(t, err)
	for _, origin := range permission.Origins() {
		for _, a := range list.Offered(permission.Policy{Origin: origin, CallerID: "x"}) {
			in, out := a.Schemas()
			assert.NotNil(t, in, a.ID())
			assert.NotNil(t, out, a.ID())
		}
	}
}

// An assistant works on the folder of its conversation, and on no other.
func TestOnlyAConnectedProgramMayNameAFolder(t *testing.T) {
	list, err := actions.Default(newLibrary())
	require.NoError(t, err)
	named := 0
	for _, a := range list.All() {
		if in := a.InputFor(permission.Assistant); in != nil {
			assert.NotContains(t, in.Properties, actions.FolderParam, a.ID())
		}
		if in := a.InputFor(permission.Connection); in != nil && in.Properties[actions.FolderParam] != nil {
			named++
		}
	}
	assert.Positive(t, named)
}
