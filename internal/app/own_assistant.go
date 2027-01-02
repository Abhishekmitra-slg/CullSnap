package app

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/ownkey"
	"cullsnap/internal/assistant"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"cullsnap/internal/logger"
	"cullsnap/internal/outbound"
	"cullsnap/internal/storage"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"sync"
	"time"
)

const (
	// ownAssistantSwitch keeps CullSnap's own assistant hidden until it has been
	// tried with a real key, also once other assistants are offered.
	ownAssistantSwitch = "CULLSNAP_OWN_ASSISTANT"
	ownAssistantID     = "own"
	ownAssistantName   = "CullSnap's assistant"
	// ownAssistantKey is where the choice, the test and the agreement are stored.
	ownAssistantKey = "assistant.own"
	// ownConsentVersion is the version of what the person agrees to before the
	// assistant gets their photos. It is not that of an analysis: a conversation
	// also sends marks, scores, groups of faces and what the person writes.
	ownConsentVersion = 1
	// ownDefaultLimit is what a conversation may cost until the person says
	// otherwise, and ownTokens bounds one whose model has no known price.
	ownDefaultLimit = budget.USD / 2
	ownMaxLimit     = 100 * budget.USD
	ownTokens       = 2_000_000
)

var (
	errOwnAssistantOff   = userError("CullSnap's assistant is not available yet")
	errOwnNotReady       = userError("Set up CullSnap's assistant in Settings first")
	errOwnNoTools        = userError("CullSnap's assistant can't use this model")
	errOwnConsentChanged = userError("The text has changed. Read it again")
)

type ownRecord struct {
	Provider string         `json:"provider"`
	Model    string         `json:"model"`
	Probe    llm.ToolProbe  `json:"probe"`
	Consent  *consentRecord `json:"consent,omitempty"`
	Limit    budget.Money   `json:"limit"`
}

type ownMoney struct {
	mu sync.Mutex
	// run names the conversation in the ledger, so that its limit also holds
	// after it had rested.
	run string
	// limit is what this conversation may cost, and step what each "go on" adds.
	limit, step budget.Money
	tokens      int64
	atLimit     bool
	// changed counts the changes of any provider's address, way of signing in
	// and key. A conversation holds the count it started with. One count for all
	// providers, so that it can be read before it is known which one is used.
	changed int
}

// OwnAssistantProvider is a provider that CullSnap's assistant could use.
type OwnAssistantProvider struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
	// Tested says that the connection test of the provider has passed.
	Tested bool `json:"tested"`
}

// OwnAssistant is how CullSnap's own assistant is set up.
type OwnAssistant struct {
	Providers  []OwnAssistantProvider `json:"providers"`
	ProviderID string                 `json:"providerID"`
	Model      string                 `json:"model"`
	// SendsTo is the address that photos go to, "" before a choice.
	SendsTo string `json:"sendsTo"`
	// Tested says that the model can use tools, and Agreed that the person agreed
	// to what is sent. Both are needed before a conversation.
	Tested bool `json:"tested"`
	Agreed bool `json:"agreed"`
	// Free says that the provider is on this computer or in the person's
	// network, so that no money is counted.
	Free bool `json:"free"`
	// LimitUSD is what one conversation may cost.
	LimitUSD float64 `json:"limitUSD"`
	// Priced is false where nobody knows the price, so that only tokens can be
	// counted.
	Priced bool `json:"priced"`
}

func (a *App) beginOwnAssistant(what string) (context.Context, func(*error), error) {
	if os.Getenv(ownAssistantSwitch) != "1" {
		return nil, nil, errOwnAssistantOff
	}
	return a.beginAgents(what)
}

func (a *App) ownRecord() (ownRecord, error) {
	stored, err := a.store.GetConfig(ownAssistantKey)
	if err != nil {
		return ownRecord{}, fmt.Errorf("failed to read the assistant's settings: %w", err)
	}
	var r ownRecord
	if stored != "" {
		// A record that can't be read is set up again.
		if err := json.Unmarshal([]byte(stored), &r); err != nil {
			logger.Log.Warn("app: the assistant's settings can't be read", slog.Any("error", err))
			r = ownRecord{}
		}
	}
	if r.Limit <= 0 {
		r.Limit = ownDefaultLimit
	}
	return r, nil
}

// changeOwnRecord reads, changes and writes the record in one go.
func (a *App) changeOwnRecord(change func(*ownRecord) error) error {
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()
	return a.changeOwnRecordLocked(change)
}

// changeOwnRecordLocked is changeOwnRecord for who holds a.cloudAI.edit already.
func (a *App) changeOwnRecordLocked(change func(*ownRecord) error) error {
	r, err := a.ownRecord()
	if err != nil {
		return err
	}
	if err := change(&r); err != nil {
		return err
	}
	encoded, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("failed to store the assistant's settings: %w", err)
	}
	if err := a.store.SetConfig(ownAssistantKey, string(encoded)); err != nil {
		return fmt.Errorf("failed to store the assistant's settings: %w", err)
	}
	return nil
}

// ownProvider is the chosen provider with the assistant's model in it, which can
// differ from the one that describes photos.
func (a *App) ownProvider(r *ownRecord) (storage.AIProvider, error) {
	p, err := a.provider(r.Provider)
	if err != nil {
		return storage.AIProvider{}, err
	}
	if r.Model != "" && r.Model != p.Model {
		// A typed or listed price is that of the provider's own model.
		p.Model, p.Price, p.PriceSource = r.Model, budget.Price{}, ""
	}
	return p, nil
}

func (r *ownRecord) tested(p *storage.AIProvider) bool {
	return r.Probe.Version == llm.ToolProbeVersion && r.Probe.Model == p.Model && r.Probe.PictureTokens > 0
}

// agreed reports whether the person agreed to what is sent now, to where it goes
// now.
func (r *ownRecord) agreed(p *storage.AIProvider) bool {
	c := r.Consent
	return c != nil && c.Version == ownConsentVersion && c.Pictures == outbound.ContentVersion && c.Host == hostOf(p)
}

// GetOwnAssistant returns how CullSnap's assistant is set up.
func (a *App) GetOwnAssistant() (_ OwnAssistant, err error) {
	_, end, err := a.beginOwnAssistant("reading the assistant's setup")
	if err != nil {
		return OwnAssistant{}, err
	}
	defer end(&err)
	r, err := a.ownRecord()
	if err != nil {
		return OwnAssistant{}, err
	}
	stored, err := a.store.ListAIProviders()
	if err != nil {
		return OwnAssistant{}, fmt.Errorf("failed to list the providers: %w", err)
	}
	out := OwnAssistant{Providers: []OwnAssistantProvider{}, LimitUSD: usd(r.Limit)}
	for i := range stored {
		p := &stored[i]
		_, tested := probeOf(p)
		out.Providers = append(out.Providers, OwnAssistantProvider{ID: p.ID, Name: p.Name, Model: p.Model, Tested: tested})
		if p.ID != r.Provider {
			continue
		}
		chosen, err := a.ownProvider(&r)
		if err != nil {
			return OwnAssistant{}, err
		}
		profile, err := profileOf(&chosen)
		if err != nil {
			return OwnAssistant{}, err
		}
		price := priceOf(&chosen, profile)
		out.Free = addressOf(&chosen, profile).Local()
		out.ProviderID, out.Model, out.SendsTo = p.ID, chosen.Model, hostOf(&chosen)
		out.Tested, out.Agreed, out.Priced = r.tested(&chosen), r.agreed(&chosen), price.Known
	}
	return out, nil
}

// TestOwnAssistant chooses the provider and model, "" for the provider's own, and
// finds out whether the model can use tools. It sends a drawing, never a photo,
// and counts in the month's budget. The provider's connection test comes first.
func (a *App) TestOwnAssistant(providerID, modelName string) (_ AITestResult, err error) {
	ctx, end, err := a.beginOwnAssistant("testing the assistant's model")
	if err != nil {
		return AITestResult{}, err
	}
	defer end(&err)
	r := ownRecord{Provider: providerID, Model: modelName}
	p, err := a.ownProvider(&r)
	if err != nil {
		return AITestResult{}, err
	}
	stored, err := a.provider(providerID)
	if err != nil {
		return AITestResult{}, err
	}
	probe, ok := probeOf(&stored)
	if !ok {
		return AITestResult{}, userError("Test the provider first")
	}
	endpoint, err := a.endpoint(ctx, &p)
	if err != nil {
		return AITestResult{}, err
	}
	chatter, err := a.chatter(endpoint)
	if err != nil {
		return AITestResult{}, err
	}
	runID, err := randomID()
	if err != nil {
		return AITestResult{}, err
	}
	price := priceOf(&p, endpoint.Profile)
	run, err := budget.NewRun(a.ledger(), budget.Entry{RunID: runID, ProviderID: p.ID, ProviderName: p.Name, Model: p.Model},
		price.Price, func() (budget.Limits, error) {
			fresh, err := a.provider(providerID)
			l := budget.Limits{RunTokens: testRunTokens}
			monthLimits(&l, &fresh, price)
			return l, err
		})
	if err != nil {
		return AITestResult{}, err
	}
	reserve := func(ctx context.Context, in, out int64) (llm.Reservation, error) {
		hold, err := run.Reserve(ctx, "test", in, out)
		if err != nil {
			return nil, err
		}
		return testHold{hold: hold, price: price.Price}, nil
	}
	tools, err := llm.TestTools(ctx, chatter, p.Model, probe.Dialect, endpoint.Profile.ToolEffort, reserve)
	// The effort that the provider's test found is that of another API, and
	// some models take none of it there.
	if errors.Is(err, llm.ErrNoTools) && endpoint.Profile.ChatAPI != "" && probe.Dialect.Effort != "" {
		d := probe.Dialect
		d.Effort = ""
		tools, err = llm.TestTools(ctx, chatter, p.Model, d, "", reserve)
	}
	if err != nil {
		logger.Log.Info("app: the assistant's model test failed", "provider", providerID, "error", err)
		if errors.Is(err, llm.ErrNoTools) {
			return AITestResult{Problem: errOwnNoTools.Error(), Kind: "model"}, nil
		}
		return a.failedTest(&stored, err), nil
	}
	if err := a.changeOwnRecord(func(record *ownRecord) error {
		// An agreement is for an address, not for a model.
		if record.Provider != providerID {
			record.Consent = nil
		}
		record.Provider, record.Model, record.Probe = providerID, p.Model, tools
		return nil
	}); err != nil {
		return AITestResult{}, err
	}
	return AITestResult{Works: true, Seconds: tools.Seconds}, nil
}

func (a *App) chatter(endpoint llm.Endpoint) (llm.Chatter, error) {
	asked, err := a.providerFor(endpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to reach the provider: %w", err)
	}
	chatter, ok := asked.(llm.Chatter)
	if !ok {
		return nil, errOwnNoTools
	}
	return chatter, nil
}

// GetOwnAssistantConsent returns what using the assistant means, with photoPath
// as the sample if it is a photo of an open folder.
func (a *App) GetOwnAssistantConsent(photoPath string) (_ AIConsentRequest, err error) {
	ctx, end, err := a.beginOwnAssistant("reading what the assistant sees")
	if err != nil {
		return AIConsentRequest{}, err
	}
	defer end(&err)
	r, err := a.ownRecord()
	if err != nil {
		return AIConsentRequest{}, err
	}
	p, err := a.ownProvider(&r)
	if err != nil {
		return AIConsentRequest{}, errOwnNotReady
	}
	profile, err := profileOf(&p)
	if err != nil {
		return AIConsentRequest{}, err
	}
	tools, err := actions.Default(agentLibrary{a})
	if err != nil {
		return AIConsentRequest{}, fmt.Errorf("failed to list the assistant's tools: %w", err)
	}
	request := AIConsentRequest{
		Version: ownConsentVersion, Name: p.Name, Host: hostOf(&p),
		Local: addressOf(&p, profile).Local(), PrivacyPage: profile.PrivacyPage,
		Sent: append(tools.Seen(), "conversation"), NotSent: []string{"original"}, Notes: profile.Notes,
	}
	request.Sample, err = a.sampleCopy(ctx, photoPath)
	if err != nil {
		return AIConsentRequest{}, err
	}
	return request, nil
}

// AgreeToOwnAssistant records that the person agreed to what the assistant sends.
// version is that of the text they saw, host the address it named.
func (a *App) AgreeToOwnAssistant(version int, host string) (err error) {
	_, end, err := a.beginOwnAssistant("agreeing to the assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	if version != ownConsentVersion {
		return errOwnConsentChanged
	}
	return a.changeOwnRecord(func(r *ownRecord) error {
		p, err := a.ownProvider(r)
		if err != nil {
			return errOwnNotReady
		}
		if host != hostOf(&p) {
			return userError("The provider's address has changed. Read the text again")
		}
		r.Consent = &consentRecord{
			Version: ownConsentVersion, Pictures: outbound.ContentVersion, Host: host, At: time.Now().Unix(),
		}
		return nil
	})
}

// WithdrawOwnAssistantConsent takes the agreement back and ends a conversation.
func (a *App) WithdrawOwnAssistantConsent() (err error) {
	ctx, end, err := a.beginOwnAssistant("withdrawing the assistant's agreement")
	if err != nil {
		return err
	}
	defer end(&err)
	if err := a.changeOwnRecord(func(r *ownRecord) error {
		r.Consent = nil
		return nil
	}); err != nil {
		return err
	}
	return a.stopOwnConversation(ctx)
}

func (a *App) stopOwnConversation(ctx context.Context) error {
	manager := a.conversationManager()
	if manager == nil || manager.AssistantID() != ownAssistantID {
		return nil
	}
	stop, cancel := endingContext(ctx)
	defer cancel()
	if err := manager.Stop(stop); err != nil {
		return fmt.Errorf("failed to end the conversation: %w", err)
	}
	return nil
}

// ownProviderChanged makes a running conversation send nothing more: it holds
// the address and the key it started with. It is called again once a change is
// saved, for a conversation that started in between.
func (a *App) ownProviderChanged() {
	a.own.mu.Lock()
	defer a.own.mu.Unlock()
	a.own.changed++
}

func (a *App) ownChanges() int {
	a.own.mu.Lock()
	defer a.own.mu.Unlock()
	return a.own.changed
}

// forgetOwnSetup takes the assistant's agreement and test with a provider away,
// as both were for another address. a.cloudAI.edit is held.
func (a *App) forgetOwnSetup(providerID string) error {
	r, err := a.ownRecord()
	if err != nil || r.Provider != providerID {
		return err
	}
	return a.changeOwnRecordLocked(func(record *ownRecord) error {
		record.Consent, record.Probe = nil, llm.ToolProbe{}
		return nil
	})
}

// forgetOwnConsent takes the assistant's agreement with a provider away, as the
// person took back what may be sent there. A running conversation sends nothing
// more: ownLimits refuses. a.cloudAI.edit is held.
func (a *App) forgetOwnConsent(providerID string) error {
	r, err := a.ownRecord()
	if err != nil || r.Provider != providerID || r.Consent == nil {
		return err
	}
	return a.changeOwnRecordLocked(func(record *ownRecord) error {
		record.Consent = nil
		return nil
	})
}

// SetOwnAssistantLimit sets what one conversation may cost, in dollars. It holds
// from the next conversation on; a running one is raised with ContinueAssistant.
func (a *App) SetOwnAssistantLimit(dollars float64) (err error) {
	_, end, err := a.beginOwnAssistant("setting the assistant's limit")
	if err != nil {
		return err
	}
	defer end(&err)
	limit := budget.Money(math.Round(dollars * float64(budget.USD)))
	if !(dollars > 0) || limit <= 0 || limit > ownMaxLimit {
		return userError("Choose an amount between $0.01 and $100")
	}
	return a.changeOwnRecord(func(r *ownRecord) error {
		r.Limit = limit
		return nil
	})
}

// ownWho checks that the assistant is set up and says who it is, and starts the
// money of a new conversation.
func (a *App) ownWho() (assistant.Assistant, error) {
	if os.Getenv(ownAssistantSwitch) != "1" {
		return assistant.Assistant{}, errOwnAssistantOff
	}
	r, p, err := a.readyOwn()
	if err != nil {
		return assistant.Assistant{}, err
	}
	runID, err := randomID()
	if err != nil {
		return assistant.Assistant{}, err
	}
	profile, err := profileOf(&p)
	if err != nil {
		return assistant.Assistant{}, err
	}
	price := priceOf(&p, profile)
	priced := price.Known && price.Source != llm.PriceLocal
	a.own.mu.Lock()
	defer a.own.mu.Unlock()
	a.own.run, a.own.limit, a.own.step, a.own.tokens, a.own.atLimit = runID, r.Limit, r.Limit, ownTokens, false
	return assistant.Assistant{
		ID: ownAssistantID, Name: ownAssistantName, Model: p.Model, SendsTo: p.Name, Builtin: true,
		Money: func() (int, int) {
			if !priced {
				return 0, 0
			}
			a.own.mu.Lock()
			defer a.own.mu.Unlock()
			cent := budget.USD / 100
			return int(a.own.limit / cent), int(a.own.step / cent)
		},
	}, nil
}

// readyOwn returns the setup if a conversation may start with it.
func (a *App) readyOwn() (ownRecord, storage.AIProvider, error) {
	r, err := a.ownRecord()
	if err != nil {
		return ownRecord{}, storage.AIProvider{}, err
	}
	p, err := a.ownProvider(&r)
	if err != nil || !r.tested(&p) || !r.agreed(&p) {
		return ownRecord{}, storage.AIProvider{}, errOwnNotReady
	}
	return r, p, nil
}

// raiseOwnLimit lets the conversation spend the same amount again, if a limit is
// what paused it.
func (a *App) raiseOwnLimit() {
	a.own.mu.Lock()
	defer a.own.mu.Unlock()
	if a.own.atLimit {
		a.own.limit += a.own.step
		a.own.tokens += ownTokens
		a.own.atLimit = false
	}
}

func (a *App) noteOwnStop(stop agent.StopReason) {
	a.own.mu.Lock()
	defer a.own.mu.Unlock()
	a.own.atLimit = stop == agent.StopBudget
}

// ownLimits is asked before every request, so that a withdrawn agreement, another
// address or a lowered budget holds at once.
func (a *App) ownLimits(providerID, host string, changes int, price llm.Price) func() (budget.Limits, error) {
	return func() (budget.Limits, error) {
		r, p, err := a.readyOwn()
		if err != nil || r.Provider != providerID || hostOf(&p) != host || a.ownChanges() != changes {
			return budget.Limits{}, &ownkey.Failure{
				Reason: "The assistant's setup has changed. Start a new conversation", Err: err,
			}
		}
		a.own.mu.Lock()
		l := budget.Limits{RunCost: a.own.limit, RunTokens: a.own.tokens}
		a.own.mu.Unlock()
		if price.Known && price.Source != llm.PriceLocal {
			l.RunTokens = 0 // the money bounds it
		}
		monthLimits(&l, &p, price)
		return l, nil
	}
}

func (a *App) prepareOwn(ctx context.Context) (assistant.Prepared, error) {
	// Read before the provider, the address and the key, so that a change in
	// between counts.
	changes := a.ownChanges()
	r, p, err := a.readyOwn()
	if err != nil {
		return assistant.Prepared{}, err
	}
	endpoint, err := a.endpoint(ctx, &p)
	if err != nil {
		return assistant.Prepared{}, err
	}
	chatter, err := a.chatter(endpoint)
	if err != nil {
		return assistant.Prepared{}, err
	}
	price := priceOf(&p, endpoint.Profile)
	a.own.mu.Lock()
	runID := a.own.run
	a.own.mu.Unlock()
	run, err := budget.NewRun(a.ledger(), budget.Entry{
		RunID: runID, ProviderID: p.ID, ProviderName: p.Name, Model: p.Model, Priced: price.Known,
	}, price.Price, a.ownLimits(p.ID, hostOf(&p), changes, price))
	if err != nil {
		return assistant.Prepared{}, fmt.Errorf("failed to count the conversation: %w", err)
	}
	tools, err := actions.Default(agentLibrary{a})
	if err != nil {
		return assistant.Prepared{}, fmt.Errorf("failed to list the assistant's tools: %w", err)
	}
	return assistant.Prepared{Own: func(scope actions.Scope) (agent.Runner, error) {
		return ownkey.New(ownkey.Config{
			Chatter: chatter, Model: p.Model, Dialect: r.Probe.Dialect, PictureTokens: r.Probe.PictureTokens,
			Price: price.Price, Run: run, Tools: tools, Scope: scope,
		})
	}}, nil
}
