package vlm

import (
	"cullsnap/internal/describe"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The engines on this computer get only what fits in their context; a provider
// gets all of it.
func TestLocalPromptsCutLongInstructions(t *testing.T) {
	long := strings.Repeat("a", MaxLocalInstructionsBytes-1) + "é and more"

	assert.Equal(t, long[:MaxLocalInstructionsBytes-1], LocalInstructions(long), "never half a character")
	assert.Equal(t, "short", LocalInstructions("short"))

	system, _ := localScorePrompts(describe.ScoreRequest{CustomInstructions: long})
	assert.NotContains(t, system, "and more")
	system, _ = localRankPrompts(describe.RankRequest{CustomInstructions: long})
	assert.NotContains(t, system, "and more")
	system, _ = describe.RankPrompts(describe.RankRequest{CustomInstructions: long}, "")
	assert.Contains(t, system, "and more")
}
