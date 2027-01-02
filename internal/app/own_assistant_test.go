package app

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/llmtest"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newOwnApp has a folder open and a provider that CullSnap's assistant is set up
// with and agreed to.
func newOwnApp(t *testing.T) *cloudFixture {
	t.Helper()
	t.Setenv(agentsSwitch, "1")
	t.Setenv(ownAssistantSwitch, "1")
	f := newCloudApp(t, 2)
	f.a.FolderAllowed = func(string) bool { return true }
	f.a.agents.shown.Store(filepath.Clean(f.folder))
	t.Cleanup(func() { f.a.closeAssistant(context.Background()) })

	// OpenAI's conversations go over the Responses API.
	f.server.Script(
		responsesAnswer(`{"type":"function_call","call_id":"call_1","name":"show_picture","arguments":"{}"}`),
		responsesText(probeAnswer))
	result, err := f.a.TestOwnAssistant(f.id, "")
	require.NoError(t, err)
	require.True(t, result.Works, result.Problem)
	asked, err := f.a.GetOwnAssistantConsent("")
	require.NoError(t, err)
	require.Contains(t, asked.Sent, "conversation")
	require.NoError(t, f.a.AgreeToOwnAssistant(asked.Version, asked.Host))
	return f
}

func responsesAnswer(item string) llmtest.Step {
	return llmtest.Raw(http.StatusOK, "application/json",
		`{"status":"completed","usage":{"input_tokens":100,"output_tokens":10},"output":[`+item+`]}`)
}

func responsesText(text string) llmtest.Step {
	content, _ := json.Marshal(text)
	return responsesAnswer(`{"type":"message","content":[{"type":"output_text","text":` + string(content) + `}]}`)
}

func (f *cloudFixture) talk(t *testing.T, text string) error {
	t.Helper()
	_, err := f.a.AskAssistant(AssistantPrompt{Text: text})
	return err
}

func TestOwnAssistantAnswers(t *testing.T) {
	f := newOwnApp(t)
	setup, err := f.a.GetOwnAssistant()
	require.NoError(t, err)
	assert.True(t, setup.Tested && setup.Agreed)
	assert.Equal(t, "gpt-6-luna", setup.Model)
	assert.InDelta(t, 0.5, setup.LimitUSD, 1e-9)

	before := len(f.server.Requests())
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	f.server.Script(responsesText("Two photos."))
	require.NoError(t, f.talk(t, "How many photos?"))
	require.Len(t, f.server.Requests(), before+1)
	// What it cost stands beside what it may cost, rounded up to a cent.
	assert.Contains(t, f.events, `agent:cost [{"spent":1,"limit":50}]`)
	assert.Contains(t, string(f.server.Requests()[before].Body), "How many photos?")
}

func TestOwnAssistantStopsAtItsLimit(t *testing.T) {
	f := newOwnApp(t)
	require.NoError(t, f.a.SetOwnAssistantLimit(0.000001))
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	before := len(f.server.Requests())
	require.NoError(t, f.talk(t, "Go"))
	assert.Len(t, f.server.Requests(), before, "nothing is sent beyond the limit")
	require.Contains(t, strings.Join(f.limits(), " "), `"what":"budget"`)

	// The month's budget is another limit, and no button raises it.
	require.NoError(t, f.a.SetOwnAssistantLimit(50))
	p, err := f.a.store.GetAIProvider(f.id)
	require.NoError(t, err)
	p.LimitCost = 1
	_, err = f.a.store.SaveAIProvider(p)
	require.NoError(t, err)
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	require.NoError(t, f.talk(t, "Go"))
	require.Contains(t, strings.Join(f.limits(), " "), `"what":"month"`)
}

func TestOwnAssistantNeedsTheAgreement(t *testing.T) {
	f := newOwnApp(t)
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	require.NoError(t, f.a.WithdrawAIConsent(f.id))
	setup, err := f.a.GetOwnAssistant()
	require.NoError(t, err)
	assert.False(t, setup.Agreed)

	before := len(f.server.Requests())
	require.Error(t, f.talk(t, "Go"))
	assert.Len(t, f.server.Requests(), before)
	require.ErrorIs(t, f.a.StartAssistant(ownAssistantID, f.folder), errOwnNotReady)
}

func TestOwnAssistantIsHiddenWithoutItsSwitch(t *testing.T) {
	f := newOwnApp(t)
	t.Setenv(ownAssistantSwitch, "")
	_, err := f.a.GetOwnAssistant()
	require.ErrorIs(t, err, errOwnAssistantOff)
	require.ErrorIs(t, f.a.StartAssistant(ownAssistantID, f.folder), errOwnAssistantOff)
}

// limits are the limit events that the window was sent.
func (f *cloudFixture) limits() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(f.events), func(e string) bool { return !strings.HasPrefix(e, "agent:limit ") })
}

// refused says that the next message sends nothing.
func (f *cloudFixture) refused(t *testing.T) {
	t.Helper()
	before := len(f.server.Requests())
	f.server.Default(responsesText("must not be asked"))
	require.Error(t, f.talk(t, "Go"))
	assert.Len(t, f.server.Requests(), before)
}

func TestOwnAssistantSendsNothingAfterANewKey(t *testing.T) {
	f := newOwnApp(t)
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	f.server.Script(responsesText("Two photos."))
	require.NoError(t, f.talk(t, "How many?"))

	require.NoError(t, f.a.SaveAIProviderKey(f.id, testKey, false))
	f.refused(t)
}

func TestOwnAssistantIsSetUpAgainAfterANewAddress(t *testing.T) {
	f := newOwnApp(t)
	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Own server", BaseURL: "https://ai.example.com/v1", Model: "m"})
	require.NoError(t, err)
	require.NoError(t, f.a.SaveAIProviderKey(id, testKey, false))
	f.server.Script(llmtest.Answer(probeAnswer))
	result, err := f.a.TestAIProvider(id)
	require.NoError(t, err)
	require.True(t, result.Works, result.Problem)
	f.server.Script(
		llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{{ID: "c1", Name: "show_picture", Arguments: "{}"}}}),
		llmtest.Answer(probeAnswer))
	result, err = f.a.TestOwnAssistant(id, "")
	require.NoError(t, err)
	require.True(t, result.Works, result.Problem)

	setup, err := f.a.GetOwnAssistant()
	require.NoError(t, err)
	require.False(t, setup.Agreed, "an agreement is for one provider")
	asked, err := f.a.GetOwnAssistantConsent("")
	require.NoError(t, err)
	require.Error(t, f.a.AgreeToOwnAssistant(asked.Version, "elsewhere.example.com"))
	require.NoError(t, f.a.AgreeToOwnAssistant(asked.Version, asked.Host))
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))

	_, err = f.a.SaveAIProvider(AIProviderInput{ID: id, Profile: "custom", Name: "Own server", BaseURL: "https://ai.example.com/v2", Model: "m"})
	require.NoError(t, err)
	setup, err = f.a.GetOwnAssistant()
	require.NoError(t, err)
	assert.False(t, setup.Agreed)
	assert.False(t, setup.Tested)
	f.refused(t)
}

func TestOwnLimitsRefuseAnotherSetup(t *testing.T) {
	f := newOwnApp(t)
	p, err := f.a.provider(f.id)
	require.NoError(t, err)
	host, changes := hostOf(&p), f.a.ownChanges()

	_, err = f.a.ownLimits(f.id, host, changes, llm.Price{})()
	require.NoError(t, err)
	for name, limits := range map[string]func() (budget.Limits, error){
		"another provider": f.a.ownLimits("other", host, changes, llm.Price{}),
		"another host":     f.a.ownLimits(f.id, "elsewhere.example.com", changes, llm.Price{}),
		"changed since":    f.a.ownLimits(f.id, host, changes-1, llm.Price{}),
	} {
		_, err := limits()
		assert.Error(t, err, name)
	}
}

func TestOwnLimitIsRaisedOnlyAfterItPaused(t *testing.T) {
	f := newOwnApp(t)
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	f.a.raiseOwnLimit()
	assert.Equal(t, ownDefaultLimit, f.a.own.limit)

	f.a.noteOwnStop(agent.StopBudget)
	f.a.raiseOwnLimit()
	f.a.raiseOwnLimit()
	assert.Equal(t, 2*ownDefaultLimit, f.a.own.limit)

	f.a.noteOwnStop(agent.StopMonthBudget)
	f.a.raiseOwnLimit()
	assert.Equal(t, 2*ownDefaultLimit, f.a.own.limit)
}

// addOwnServer adds a server of the person's own and passes its connection test.
func (f *cloudFixture) addOwnServer(t *testing.T, address string) string {
	t.Helper()
	id, err := f.a.SaveAIProvider(AIProviderInput{Profile: "custom", Name: "Own server", BaseURL: address, Model: "m"})
	require.NoError(t, err)
	require.NoError(t, f.a.SaveAIProviderKey(id, testKey, false))
	f.server.Script(llmtest.Answer(probeAnswer))
	result, err := f.a.TestAIProvider(id)
	require.NoError(t, err)
	require.True(t, result.Works, result.Problem)
	return id
}

// useOwnServer sets CullSnap's assistant up with a server of addOwnServer.
func (f *cloudFixture) useOwnServer(t *testing.T, id string) {
	t.Helper()
	f.server.Script(
		llmtest.Complete(llmtest.Completion{Calls: []llmtest.ToolCall{{ID: "c1", Name: "show_picture", Arguments: "{}"}}}),
		llmtest.Answer(probeAnswer))
	result, err := f.a.TestOwnAssistant(id, "")
	require.NoError(t, err)
	require.True(t, result.Works, result.Problem)
}

func (f *cloudFixture) agreeOwn(t *testing.T) {
	t.Helper()
	asked, err := f.a.GetOwnAssistantConsent("")
	require.NoError(t, err)
	require.NoError(t, f.a.AgreeToOwnAssistant(asked.Version, asked.Host))
}

func TestOwnAgreementIsForOneProvider(t *testing.T) {
	f := newOwnApp(t)
	first := f.addOwnServer(t, "https://ai.example.com/v1")
	second := f.addOwnServer(t, "https://ai.example.com/v1")
	f.useOwnServer(t, first)
	f.agreeOwn(t)

	// The same address, but another account with terms of its own.
	f.useOwnServer(t, second)
	setup, err := f.a.GetOwnAssistant()
	require.NoError(t, err)
	assert.False(t, setup.Agreed)
}

func TestOwnAssistantSendsNothingAfterAnotherWayOfSigningIn(t *testing.T) {
	f := newOwnApp(t)
	id := f.addOwnServer(t, "https://ai.example.com/v1")
	f.useOwnServer(t, id)
	f.agreeOwn(t)
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	f.server.Script(llmtest.Answer("Two photos."))
	require.NoError(t, f.talk(t, "How many?"))

	_, err := f.a.SaveAIProvider(AIProviderInput{
		ID: id, Profile: "custom", Name: "Own server", BaseURL: "https://ai.example.com/v1", Auth: llm.AuthAPIKey, Model: "m",
	})
	require.NoError(t, err)
	setup, err := f.a.GetOwnAssistant()
	require.NoError(t, err)
	require.True(t, setup.Agreed, "the agreement is for the address, which is the same")
	f.refused(t)
}

func TestOwnConversationKeepsToItsProvider(t *testing.T) {
	f := newOwnApp(t)
	first := f.addOwnServer(t, "https://ai.example.com/v1")
	second := f.addOwnServer(t, "https://ai.example.com/v1")
	f.useOwnServer(t, first)
	f.agreeOwn(t)
	require.NoError(t, f.a.StartAssistant(ownAssistantID, f.folder))
	f.server.Script(llmtest.Answer("Two photos."))
	require.NoError(t, f.talk(t, "How many?"))

	// The same address, agreed to anew, is still another account.
	f.useOwnServer(t, second)
	f.agreeOwn(t)
	f.refused(t)
}
