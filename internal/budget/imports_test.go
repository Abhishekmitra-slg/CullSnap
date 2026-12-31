package budget_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The packages under the AI features use nothing of CullSnap but the logger, so
// that each can be reviewed and tested on its own.
func TestFoundationImports(t *testing.T) {
	for _, name := range []string{"budget", "secrets", "outbound"} {
		t.Run(name, func(t *testing.T) {
			out, err := exec.CommandContext(context.Background(), "go", "list", "-f",
				`{{join .Imports " "}}`, "cullsnap/internal/"+name).Output()
			require.NoError(t, err)
			for _, imported := range strings.Fields(string(out)) {
				if other, ours := strings.CutPrefix(imported, "cullsnap/internal/"); ours {
					assert.Equal(t, "logger", other, "%s may not import %s", name, other)
				}
			}
		})
	}
}
