package vlm

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The engines on this computer get byte for byte the prompts that they got
// before there were remote providers, so that PromptVersion can stay 1. The
// golden file was written by the code of that time: don't write it again
// without raising PromptVersion.
func TestLocalPromptsUnchanged(t *testing.T) {
	want, err := os.ReadFile("testdata/local_prompt.golden")
	require.NoError(t, err)

	var b strings.Builder
	section := func(name, text string) { b.WriteString("=== " + name + " ===\n" + text + "\n") }
	system, user := localScorePrompts(ScoreRequest{FaceCount: 2, Sharpness: 0.8349})
	section("system", system)
	withText, _ := localScorePrompts(ScoreRequest{CustomInstructions: "Prefer candid moments."})
	section("system with instructions", withText)
	section("describe", user)
	_, bare := localScorePrompts(ScoreRequest{})
	section("describe without faces, sharpness 0", bare)
	_, rank := rankPrompts(RankRequest{PhotoScores: []PhotoContext{
		{Aesthetic: 0.7, Sharpness: 0.615, FaceCount: 1, Issues: []string{"soft focus", "harsh light"}}, {},
	}}, "")
	section("rank", rank)

	assert.Equal(t, string(want), b.String())
}

func TestStage4PromptWithoutSharpness(t *testing.T) {
	known := Stage4Prompt(Stage4Input{SharpnessScore: 0.5, SharpnessKnown: true})
	unknown := Stage4Prompt(Stage4Input{SharpnessScore: 0.5})
	assert.Equal(t, strings.Replace(known, "Sharpness score: 0.50\n", "", 1), unknown)
	assert.NotContains(t, unknown, "Sharpness")
}

func TestSchemasAreStrict(t *testing.T) {
	var check func(t *testing.T, node map[string]any)
	check = func(t *testing.T, node map[string]any) {
		for _, banned := range []string{"minimum", "maximum", "maxItems"} {
			assert.NotContains(t, node, banned)
		}
		if items, ok := node["items"].(map[string]any); ok {
			check(t, items)
		}
		props, ok := node["properties"].(map[string]any)
		if !ok {
			return
		}
		assert.Equal(t, false, node["additionalProperties"])
		assert.Len(t, node["required"], len(props))
		for _, name := range node["required"].([]any) {
			assert.Contains(t, props, name)
		}
		for _, p := range props {
			check(t, p.(map[string]any))
		}
	}
	for name, schema := range map[string]json.RawMessage{"score": scoreSchema, "ranking": rankingSchema} {
		t.Run(name, func(t *testing.T) {
			var node map[string]any
			require.NoError(t, json.Unmarshal(schema, &node))
			check(t, node)
		})
	}
}
