package scoring

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// The message must reach the user as it is, so it has to survive the wrapping.
func TestExplainLoadError(t *testing.T) {
	missing := explainLoadError(fmt.Errorf("load: %w", windows.ERROR_MOD_NOT_FOUND))
	var shown interface{ UserMessage() string }
	require.True(t, errors.As(fmt.Errorf("init: %w", errors.Join(missing)), &shown))
	require.Contains(t, shown.UserMessage(), "Visual C++ Redistributable")
	require.ErrorIs(t, missing, windows.ERROR_MOD_NOT_FOUND)

	other := errors.New("something else")
	require.Equal(t, other, explainLoadError(other))
}
