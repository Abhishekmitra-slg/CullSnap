package app

import (
	"context"
	"cullsnap/internal/llm"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Ollama and LM Studio bring their address, need no key and cost nothing. The
// person may point them at another computer.
func TestProgramProfiles(t *testing.T) {
	f := newCloudApp(t, 1)
	for _, tt := range []struct {
		name string
		in   AIProviderInput
		url  string
		bad  bool
	}{
		{name: "own address", in: AIProviderInput{Profile: "ollama", Auth: "api-key"}, url: "http://localhost:11434/v1"},
		{name: "other port", in: AIProviderInput{Profile: "lmstudio", BaseURL: "http://127.0.0.1:9999/v1"}, url: "http://127.0.0.1:9999/v1"},
		{
			name: "in the network", in: AIProviderInput{Profile: "ollama", BaseURL: "http://192.168.1.20:11434/v1", PlainHTTP: true},
			url: "http://192.168.1.20:11434/v1",
		},
		{name: "unencrypted without leave", in: AIProviderInput{Profile: "ollama", BaseURL: "http://192.168.1.20:11434/v1"}, bad: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id, err := f.a.SaveAIProvider(tt.in)
			if tt.bad {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			p, err := f.a.store.GetAIProvider(id)
			require.NoError(t, err)
			assert.Equal(t, tt.url, p.BaseURL)
			assert.Empty(t, p.Auth)
			all, err := f.a.GetAIProviders()
			require.NoError(t, err)
			for _, info := range all.Providers {
				if info.ID == id {
					assert.True(t, info.Local)
					assert.Equal(t, "none", info.KeyState)
					assert.NotEmpty(t, info.Name)
				}
			}
		})
	}
}

// A program on this computer can pass photos on to another one. Such a model is
// neither saved, listed, tested nor run.
func TestModelThatRunsElsewhereIsRefused(t *testing.T) {
	f := newCloudApp(t, 1)
	_, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Mine", BaseURL: "http://localhost:11434/v1", Model: "gpt-oss:120b-cloud"})
	assert.ErrorIs(t, err, errRunsElsewhere)

	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Mine", BaseURL: "http://localhost:11434/v1", Model: "alias"})
	require.NoError(t, err)
	f.a.cloudAI.runsHere = func(context.Context, llm.Endpoint, string) error { return llm.ErrRunsElsewhere }
	_, err = f.a.TestAIProvider(id)
	assert.ErrorIs(t, err, errRunsElsewhere)
}
