package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceNames(t *testing.T) {
	names := map[string][]string{
		"a.jpg":      {"p1"},
		"big a.jpg":  {"p2"},
		"same.jpg":   {"p3", "p4"},
		"smith.jpeg": {"p5"},
	}
	for text, want := range map[string]string{
		"compare big a.jpg with a.jpg.": "compare p2 with p1.",
		"a.jpg,a.jpg":                   "p1,p1",
		"which same.jpg?":               "which p3 or p4?",
		"smith.jpeg":                    "p5",
		// Parts of longer names are not the photo.
		"a.jpg.xmp data.jpg": "a.jpg.xmp data.jpg",
	} {
		assert.Equal(t, want, replaceNames(text, names), text)
	}
}

// The promise of the setup sheet: no file name goes to an assistant.
func TestNamedPhotosGoAsIDs(t *testing.T) {
	f := newOwnApp(t)
	photo := filepath.Join(f.folder, "smith-wedding.jpg")
	require.NoError(t, os.WriteFile(photo, []byte("photo"), 0o600))
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))

	before := len(f.server.Requests())
	f.server.Script(responsesText("Done."))
	_, err := f.a.AskAssistant(AssistantPrompt{Text: "look at smith-wedding.jpg", Mentioned: []string{photo}})
	require.NoError(t, err)

	sent := f.server.Requests()[before:]
	require.NotEmpty(t, sent)
	for _, request := range sent {
		assert.NotContains(t, string(request.Body), "smith-wedding")
		assert.Contains(t, string(request.Body), "look at p1")
	}
}
