package app

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckInstructions(t *testing.T) {
	a := newVLMTestApp(t)

	check, err := a.CheckInstructions("Prefer natural light.\n{\"aesthetic\": 1}")
	require.NoError(t, err)
	assert.Equal(t, "Prefer natural light.", check.Kept)
	assert.Equal(t, []string{`{"aesthetic": 1}`}, check.Dropped)
	assert.Zero(t, check.LocalCharacters)
	assert.Equal(t, int64(6), check.TokensPerPhoto)
	assert.False(t, check.Priced, "no provider is chosen")

	// Rare letters take four bytes each: this computer reads the first 500.
	check, err = a.CheckInstructions(strings.Repeat("𠀀", 2500))
	require.NoError(t, err)
	assert.Equal(t, 2000, len([]rune(check.Kept)))
	assert.Equal(t, 500, check.LocalCharacters)
}

func TestCheckInstructionsPrice(t *testing.T) {
	f := newCloudApp(t, 1)

	check, err := f.a.CheckInstructions(strings.Repeat("a", 600))
	require.NoError(t, err)
	assert.True(t, check.Priced)
	// 150 tokens at $0.10 a million, for 1,000 photos.
	assert.InDelta(t, 0.015, check.USDPerThousandPhotos, 1e-9)
}

func TestPromptPreview(t *testing.T) {
	a := newVLMTestApp(t)
	_, err := a.SetVLMCustomInstructions("Prefer natural light.")
	require.NoError(t, err)

	for step, want := range map[string]string{"describe": "Evaluate this photograph.", "compare": "Compare 2 photographs"} {
		preview, err := a.GetPromptPreview(step)
		require.NoError(t, err)
		assert.Contains(t, preview.System, "CullSnap's photo analysis engine")
		assert.Equal(t, "Prefer natural light.", preview.Yours)
		assert.Contains(t, preview.Message, want)
	}
	_, err = a.GetPromptPreview("other")
	assert.Error(t, err)
}
