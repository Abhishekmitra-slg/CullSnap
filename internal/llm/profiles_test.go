package llm_test

import (
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/providers"
	"encoding/json"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfilesFile(t *testing.T) {
	list, err := llm.ParseProfiles(llm.ProfilesJSON)
	require.NoError(t, err)

	// Every field is required except these.
	optional := []string{"body", "detail", "notes", "costInUsage", "modelPrefix", "toolEffort", "surchargePercent", "chatAPI"}
	var raw []map[string]any
	require.NoError(t, json.Unmarshal(llm.ProfilesJSON, &raw))
	required := []string{
		"id", "name", "adapter", "baseURL", "baseURLFixed", "needsKey", "keyPage", "privacyPage",
		"auth", "dialect", "pictureForm", "maxPictures", "workers", "suggested", "tested",
	}
	for _, p := range raw {
		for _, field := range required {
			assert.Contains(t, p, field, p["id"])
		}
		for field := range p {
			assert.True(t, slices.Contains(required, field) || slices.Contains(optional, field), field)
		}
	}

	var ids []string
	for _, p := range list {
		ids = append(ids, p.ID)
		assert.NotEmpty(t, p.Name)
		assert.Contains(t, []string{llm.AuthBearer, llm.AuthAPIKey, llm.AuthXAPIKey}, p.Auth, p.ID)
		assert.Contains(t, []string{llm.PictureObject, llm.PictureString}, p.PictureForm, p.ID)
		assert.Contains(t, []llm.AnswerMode{llm.AnswerSchema, llm.AnswerJSON, llm.AnswerText}, p.Dialect.Answer, p.ID)
		assert.Contains(t, []string{llm.MaxTokens, llm.MaxCompletionTokens}, p.Dialect.MaxTokens, p.ID)
		assert.Contains(t, []string{"", "none", "low"}, p.Dialect.Effort, p.ID)
		assert.Contains(t, []string{"", "none", "low"}, p.ToolEffort, p.ID)
		assert.GreaterOrEqual(t, p.MaxPictures, 2, p.ID)
		assert.Positive(t, p.Workers, p.ID)
		for _, s := range p.Suggested {
			assert.NotEmpty(t, s.ID)
			assert.Contains(t, []string{llm.WhyCheapest, llm.WhyStronger}, s.Why)
		}
		for _, note := range p.Notes {
			assert.Regexp(t, regexp.MustCompile(`^[a-zA-Z]+$`), note)
		}
		if p.Tested != "" {
			_, err := time.Parse(time.DateOnly, p.Tested)
			assert.NoError(t, err, p.ID)
		}
		if p.ID == llm.ProfileCustom {
			assert.False(t, p.BaseURLFixed)
			assert.Empty(t, p.BaseURL)
			continue
		}
		// A program on the person's own computer needs no key, and its address
		// can be changed to that of another computer.
		program := p.ID == "ollama" || p.ID == "lmstudio"
		assert.Equal(t, !program, p.BaseURLFixed, p.ID)
		assert.Equal(t, !program, p.NeedsKey, p.ID)
		if program {
			assert.Regexp(t, "^http://localhost:", p.BaseURL, p.ID)
			assert.Empty(t, p.KeyPage, p.ID)
		} else {
			assert.Regexp(t, "^https://", p.BaseURL, p.ID)
			assert.Regexp(t, "^https://", p.KeyPage, p.ID)
		}
		assert.Regexp(t, "^https://", p.PrivacyPage, p.ID)
		checked, err := llm.CheckBaseURL(p.BaseURL, false)
		require.NoError(t, err)
		assert.Equal(t, p.BaseURL, checked, p.ID)
		_, err = providers.New(llm.Endpoint{Profile: p, BaseURL: p.BaseURL})
		assert.NoError(t, err, p.ID)
	}
	assert.Equal(t, []string{"openai", "gemini", "openrouter", "anthropic", "mistral", "groq", "ollama", "lmstudio", "custom"}, ids)

	_, err = llm.ParseProfiles([]byte(`[{"unknown":1}]`))
	assert.Error(t, err)
}

// No company was tried with a real key yet, so a release offers only LM Studio,
// which was tried in the app, and the custom server.
func TestOffered(t *testing.T) {
	for _, p := range llm.Profiles() {
		assert.Equal(t, p.ID == "lmstudio", p.Tested != "", p.ID)
	}
	release := llm.Offered(false)
	require.Len(t, release, 2)
	assert.Equal(t, "lmstudio", release[0].ID)
	assert.Equal(t, llm.ProfileCustom, release[1].ID)
	assert.Len(t, llm.Offered(true), len(llm.Profiles()))
}

func TestProfilesAreCopies(t *testing.T) {
	p, ok := llm.ProfileByID("openai")
	require.True(t, ok)
	p.Body["store"] = true
	p.Suggested[0].ID = "changed"
	again, _ := llm.ProfileByID("openai")
	assert.Equal(t, false, again.Body["store"])
	assert.Equal(t, "gpt-6-luna", again.Suggested[0].ID)
	_, ok = llm.ProfileByID("nobody")
	assert.False(t, ok)
}

func TestPrices(t *testing.T) {
	n, err := llm.ParsePrices()
	require.NoError(t, err)
	assert.Equal(t, 11, n)

	openai, _ := llm.ProfileByID("openai")
	e := llm.Endpoint{Profile: openai, BaseURL: openai.BaseURL}
	typed := budget.Price{Input: 1, Output: 2, Known: true}
	listed := budget.Price{Input: 3, Output: 4, Known: true}

	bundled := llm.ResolvePrice(e, "gpt-6-luna", budget.Price{}, budget.Price{})
	assert.Equal(t, llm.Price{
		Price: budget.Price{Input: 100, Output: 500, Known: true}, Source: llm.PriceBundled, Date: "2026-12-31",
	}, bundled)
	assert.Equal(t, llm.PriceTyped, llm.ResolvePrice(e, "gpt-6-luna", typed, listed).Source)
	assert.Equal(t, llm.PriceListed, llm.ResolvePrice(e, "gpt-6-luna", budget.Price{}, listed).Source)
	assert.Equal(t, llm.Price{}, llm.ResolvePrice(e, "nobody", budget.Price{}, budget.Price{}))
	local := llm.ResolvePrice(llm.Endpoint{BaseURL: "http://localhost/v1"}, "x", typed, listed)
	assert.Equal(t, llm.Price{Price: budget.Price{Known: true}, Source: llm.PriceLocal}, local)

	anthropic := llm.Endpoint{Profile: llm.Profile{ID: "anthropic"}, BaseURL: "https://api.anthropic.com"}
	assert.EqualValues(t, 100000, llm.ResolvePrice(anthropic, "claude-haiku-5-5", budget.Price{}, budget.Price{}).MaxInput)
}

func TestParseDollars(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want budget.Money
		ok   bool
	}{
		{"0", 0, true},
		{"1", budget.USD, true},
		{"0.0000001", 100, true},
		{"1e-7", 100, true},
		{"0.0000000001", 1, true}, // rounded up
		{"-1", 0, false},
		{"1/3", 0, false},
		{"0x10", 0, false},
		{"1e99999999", 0, false},
		{"99999999999", 0, false},
		{"", 0, false},
		{"NaN", 0, false},
	} {
		got, ok := llm.ParseDollars(tt.in)
		assert.Equal(t, tt.want, got, tt.in)
		assert.Equal(t, tt.ok, ok, tt.in)
	}
}
