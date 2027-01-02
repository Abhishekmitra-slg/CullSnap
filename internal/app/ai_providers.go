package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"cullsnap/internal/budget"
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/providers"
	"cullsnap/internal/logger"
	"cullsnap/internal/outbound"
	"cullsnap/internal/scanner"
	"cullsnap/internal/secrets"
	"cullsnap/internal/storage"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// consentVersion is the version of the text the person agrees to. Raise it
	// when more or something else is sent: everyone is then asked again.
	consentVersion = 1

	localAIProvider = "local"

	maxProviderName = 100
	maxModelName    = 200
	// testRunTokens is the cap of one connection test, which is at most five
	// requests of about 9,000 tokens.
	testRunTokens = 200_000
)

var (
	// errNoKeychain is what the window recognizes to offer a key until CullSnap closes.
	errNoKeychain       = userError("This computer has no keychain that CullSnap can use")
	errProviderChanged  = userError("The provider was changed in the meantime. Look at it again")
	errProviderGone     = userError("This provider is no longer set up")
	errKeyMissing       = userError("The API key is missing. Enter it again")
	errKeychainLocked   = userError("CullSnap could not read the key from the keychain. Unlock it and try again")
	errKeyNotDeleted    = userError("The key could not be deleted from the keychain, so nothing was changed. Unlock the keychain and try again")
	errNotReadyProvider = userError("Test the connection and agree to sending photos first")
)

// cloudAI is the state of the providers with the person's own key.
type cloudAI struct {
	edit sync.Mutex // held while a provider or its key is changed

	mu      sync.Mutex // guards what follows
	keys    secrets.Store
	session map[string]bool                    // provider ids with a key until CullSnap closes
	listed  map[string]map[string]budget.Price // by provider and model, from the last list
	test    context.CancelFunc
	testNo  int
	ticket  *cloudTicket            // of the last estimate
	paused  map[string]*cloudTicket // by folder
	running map[*cloudRun]struct{}

	// Replaced by tests only.
	newProvider func(llm.Endpoint) (llm.Provider, error)
	newGate     func(workers int) *llm.Gate
	runsHere    func(context.Context, llm.Endpoint, string) error
}

func (a *App) keyStore() secrets.Store {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	if a.cloudAI.keys == nil {
		a.cloudAI.keys = secrets.NewStore()
	}
	return a.cloudAI.keys
}

func (a *App) providerFor(e llm.Endpoint) (llm.Provider, error) {
	if a.cloudAI.newProvider != nil {
		return a.cloudAI.newProvider(e)
	}
	return providers.New(e)
}

// development reports whether this build also offers untested profiles.
func (a *App) development() bool {
	return a.Version == "" || a.Version == "dev" || strings.Contains(a.Version, "-dev")
}

// keyID names a key in the store. It holds the address the key was entered for,
// so that a key is never looked up for another one.
func keyID(p *storage.AIProvider) string {
	sum := sha256.Sum256([]byte(p.BaseURL))
	return p.ID + "." + hex.EncodeToString(sum[:6])
}

func randomID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("make an id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// profileOf is the profile of a provider as it is set up.
func profileOf(p *storage.AIProvider) (llm.Profile, error) {
	profile, ok := llm.ProfileByID(p.Profile)
	if !ok {
		return llm.Profile{}, userError("CullSnap no longer knows this kind of provider")
	}
	if p.Auth != "" {
		profile.Auth = p.Auth
	}
	return profile, nil
}

// addressOf is an endpoint of a provider without its key.
func addressOf(p *storage.AIProvider, profile llm.Profile) llm.Endpoint {
	return llm.Endpoint{Profile: profile, BaseURL: p.BaseURL, PlainHTTP: p.PlainHTTP}
}

func hostOf(p *storage.AIProvider) string {
	u, err := url.Parse(p.BaseURL)
	if err != nil {
		return ""
	}
	return u.Host
}

// priceOf is the price of a provider's model: nothing on this computer, else what
// was typed, what the list said, the bundled file or unknown.
func priceOf(p *storage.AIProvider, profile llm.Profile) llm.Price {
	var typed, listed budget.Price
	switch p.PriceSource {
	case "typed":
		typed = p.Price
	case "list":
		listed = p.Price
	}
	endpoint := addressOf(p, profile)
	price := llm.ResolvePrice(endpoint, p.Model, typed, listed)
	if price.Source != llm.PriceLocal {
		// The longest request a price holds for is only in the bundled file.
		price.MaxInput = llm.ResolvePrice(endpoint, p.Model, budget.Price{}, budget.Price{}).MaxInput
	}
	return price
}

// dollarsPerMillion writes a price per token as dollars per million tokens.
func dollarsPerMillion(perToken budget.Money) string {
	return strconv.FormatFloat(float64(perToken)/1000, 'f', -1, 64)
}

func usd(m budget.Money) float64 { return float64(m) / float64(budget.USD) }

type consentRecord struct {
	Version  int    `json:"version"`
	Pictures int    `json:"pictures"` // outbound.ContentVersion
	Host     string `json:"host"`
	At       int64  `json:"at"`
}

// consented reports whether the person agreed to what is sent now, to where it
// goes now.
func consented(p *storage.AIProvider) bool {
	var c consentRecord
	return p.Consent != "" && json.Unmarshal([]byte(p.Consent), &c) == nil &&
		c.Version == consentVersion && c.Pictures == outbound.ContentVersion && c.Host == hostOf(p)
}

// probeOf returns the result of the connection test, if it is one for this model.
func probeOf(p *storage.AIProvider) (llm.Probe, bool) {
	var probe llm.Probe
	if p.Probe == "" || json.Unmarshal([]byte(p.Probe), &probe) != nil {
		return llm.Probe{}, false
	}
	return probe, probe.Model == p.Model && probe.Version == llm.ProbeVersion && probe.PictureTokens > 0
}

func (a *App) provider(id string) (storage.AIProvider, error) {
	p, err := a.store.GetAIProvider(id)
	if errors.Is(err, storage.ErrAIProviderNotFound) {
		return p, errProviderGone
	}
	return p, err
}

// changeProvider applies change to the row as it is now. change can refuse it.
func (a *App) changeProvider(id string, change func(*storage.AIProvider) error) (storage.AIProvider, error) {
	p, err := a.provider(id)
	if err != nil {
		return p, err
	}
	if err := change(&p); err != nil {
		return p, err
	}
	saved, err := a.store.SaveAIProvider(p)
	switch {
	case errors.Is(err, storage.ErrAIProviderChanged):
		return p, errProviderChanged
	case errors.Is(err, storage.ErrAIProviderNotFound):
		return p, errProviderGone
	}
	return saved, err
}

// activeProvider is the provider that describes photos, if it is not this computer.
func (a *App) activeProvider() (storage.AIProvider, bool) {
	id := a.config().AIProvider
	if id == "" || id == localAIProvider {
		return storage.AIProvider{}, false
	}
	p, err := a.store.GetAIProvider(id)
	if err != nil {
		logger.Log.Debug("app: the chosen AI provider is not there", "id", id, "error", err)
		return storage.AIProvider{}, false
	}
	return p, true
}

// cloudActive reports whether a provider is chosen to describe photos.
func (a *App) cloudActive() bool {
	_, ok := a.activeProvider()
	return ok
}

// setActiveProvider records who describes photos.
func (a *App) setActiveProvider(id string) error {
	a.settings.mu.Lock()
	defer a.settings.mu.Unlock()
	if err := a.store.SetConfig("ai_provider", id); err != nil {
		return fmt.Errorf("failed to save who describes photos: %w", err)
	}
	cfg := *a.config()
	cfg.AIProvider = id
	a.settings.current.Store(&cfg)
	logger.Log.Info("app: who describes photos changed", "provider", id)
	return nil
}

// endpoint is where a provider's requests go, with its key.
func (a *App) endpoint(ctx context.Context, p *storage.AIProvider) (llm.Endpoint, error) {
	profile, err := profileOf(p)
	if err != nil {
		return llm.Endpoint{}, err
	}
	e := addressOf(p, profile)
	key, err := a.keyStore().Get(ctx, keyID(p))
	switch {
	case err == nil:
		e.Key = key
	case !profile.NeedsKey && p.KeyHint == "" && !a.hasSessionKey(p.ID):
		// A server of the person's own that was set up without a key.
	case errors.Is(err, secrets.ErrNotFound):
		return llm.Endpoint{}, errKeyMissing
	default:
		logger.Log.Warn("app: the key could not be read", "provider", p.ID, "error", err)
		return llm.Endpoint{}, errKeychainLocked
	}
	return e, nil
}

func (a *App) hasSessionKey(id string) bool {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	return a.cloudAI.session[id]
}

func (a *App) setSessionKey(id string, on bool) {
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	if a.cloudAI.session == nil {
		a.cloudAI.session = map[string]bool{}
	}
	if on {
		a.cloudAI.session[id] = true
	} else {
		delete(a.cloudAI.session, id)
	}
}

// keyState tells what the store holds, which can differ from what the row says.
func (a *App) keyState(ctx context.Context, p *storage.AIProvider, needsKey bool) (state, hint string) {
	key, err := a.keyStore().Get(ctx, keyID(p))
	switch {
	case err == nil && a.hasSessionKey(p.ID):
		return "session", key.Hint()
	case err == nil:
		return "set", key.Hint()
	case needsKey || p.KeyHint != "":
		return "missing", ""
	}
	return "none", ""
}

// AIProfileInfo is a kind of provider that can be added.
type AIProfileInfo struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	BaseURL      string   `json:"baseURL"`
	BaseURLFixed bool     `json:"baseURLFixed"`
	NeedsKey     bool     `json:"needsKey"`
	KeyPage      string   `json:"keyPage"`
	PrivacyPage  string   `json:"privacyPage"`
	Notes        []string `json:"notes"`
}

// AIProviderInfo is a provider as the window shows it. It holds no key.
type AIProviderInfo struct {
	ID        string `json:"id"`
	Profile   string `json:"profile"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Model     string `json:"model"`
	BaseURL   string `json:"baseURL"`
	PlainHTTP bool   `json:"plainHTTP"`
	Auth      string `json:"auth"`
	KeyState  string `json:"keyState"`  // "set", "session", "missing", "none"
	KeyHint   string `json:"keyHint"`   // the last 4 characters
	Tested    bool   `json:"tested"`    // for this model and address
	Consented bool   `json:"consented"` // for the current text and destination
	Active    bool   `json:"active"`
	// Dollars per million tokens, "" if unknown.
	PriceIn     string  `json:"priceIn"`
	PriceOut    string  `json:"priceOut"`
	PriceSource string  `json:"priceSource"` // "local", "typed", "listed", "bundled", ""
	PriceDate   string  `json:"priceDate"`
	LimitUSD    float64 `json:"limitUSD"` // a month, 0 for none
	LimitTokens int64   `json:"limitTokens"`
	SpentUSD    float64 `json:"spentUSD"` // this month
	SpentTokens int64   `json:"spentTokens"`
	Local       bool    `json:"local"` // on this computer or in the person's network
}

// AIProviders is what Settings shows about who can describe photos.
type AIProviders struct {
	Profiles  []AIProfileInfo  `json:"profiles"`
	Providers []AIProviderInfo `json:"providers"`
	Active    string           `json:"active"` // a provider's id, or "local"
}

// GetAIProviders returns the kinds of providers, those set up and the chosen one.
func (a *App) GetAIProviders() (_ AIProviders, err error) {
	ctx, end, err := a.begin("AI providers")
	if err != nil {
		return AIProviders{}, err
	}
	defer end(&err)

	out := AIProviders{Profiles: []AIProfileInfo{}, Providers: []AIProviderInfo{}, Active: localAIProvider}
	offered := llm.Offered(a.development())
	for i := range offered {
		p := &offered[i]
		out.Profiles = append(out.Profiles, AIProfileInfo{
			ID: p.ID, Name: p.Name, BaseURL: p.BaseURL, BaseURLFixed: p.BaseURLFixed,
			NeedsKey: p.NeedsKey, KeyPage: p.KeyPage, PrivacyPage: p.PrivacyPage, Notes: p.Notes,
		})
	}
	rows, err := a.store.ListAIProviders()
	if err != nil {
		return AIProviders{}, fmt.Errorf("failed to read the AI providers: %w", err)
	}
	active := a.config().AIProvider
	month := time.Now().Format("2006-01")
	for i := range rows {
		p := &rows[i]
		profile, err := profileOf(p)
		if err != nil {
			logger.Log.Warn("app: provider of an unknown kind left out", "id", p.ID, "profile", p.Profile)
			continue
		}
		used, err := a.store.AIUsageOfMonth(p.ID, month)
		if err != nil {
			return AIProviders{}, err
		}
		price := priceOf(p, profile)
		_, tested := probeOf(p)
		state, hint := a.keyState(ctx, p, profile.NeedsKey)
		info := AIProviderInfo{
			ID: p.ID, Profile: p.Profile, Name: p.Name, Host: hostOf(p), Model: p.Model,
			BaseURL: p.BaseURL, PlainHTTP: p.PlainHTTP, Auth: profile.Auth,
			KeyState: state, KeyHint: hint, Tested: tested, Consented: consented(p), Active: p.ID == active,
			PriceSource: string(price.Source), PriceDate: price.Date,
			LimitUSD: usd(p.LimitCost), LimitTokens: p.LimitTokens,
			SpentUSD: usd(used.Cost), SpentTokens: used.InputTokens + used.OutputTokens,
			Local: addressOf(p, profile).Local(),
		}
		if price.Known {
			info.PriceIn, info.PriceOut = dollarsPerMillion(price.Input), dollarsPerMillion(price.Output)
		}
		if info.Active {
			out.Active = p.ID
		}
		out.Providers = append(out.Providers, info)
	}
	return out, nil
}

// AIProviderInput is what the provider sheet saves. The key is not part of it.
type AIProviderInput struct {
	ID        string `json:"id"` // "" adds a provider
	Profile   string `json:"profile"`
	Name      string `json:"name"`
	BaseURL   string `json:"baseURL"` // only for a profile without a fixed one
	PlainHTTP bool   `json:"plainHTTP"`
	Auth      string `json:"auth"` // "bearer" or "api-key", only for custom
	Model     string `json:"model"`
	// A price the person typed, in dollars per million tokens. Both or neither.
	PriceIn  string `json:"priceIn"`
	PriceOut string `json:"priceOut"`
	// The budget of a month. Left out, it stays as it is, or is the default for a
	// new provider. 0 means no budget.
	LimitUSD    *float64 `json:"limitUSD,omitempty"`
	LimitTokens *int64   `json:"limitTokens,omitempty"`
}

// checkedInput is an AIProviderInput that can be stored.
type checkedInput struct {
	AIProviderInput
	profile llm.Profile
	typed   budget.Price
}

func (a *App) checkInput(in AIProviderInput) (checkedInput, error) {
	out := checkedInput{AIProviderInput: in}
	found := false
	offered := llm.Offered(a.development())
	for i := range offered {
		if offered[i].ID == in.Profile {
			out.profile, found = offered[i], true
		}
	}
	if !found {
		return out, userError("Choose a provider")
	}

	out.Name = strings.TrimSpace(in.Name)
	if out.Name == "" && out.profile.ID != llm.ProfileCustom {
		out.Name = out.profile.Name
	}
	if out.Name == "" || len(out.Name) > maxProviderName || strings.ContainsFunc(out.Name, unicode.IsControl) {
		return out, userError("Enter a name of at most 100 characters")
	}
	out.Model = strings.TrimSpace(in.Model)
	if len(out.Model) > maxModelName || strings.ContainsFunc(out.Model, unicode.IsControl) {
		return out, userError("This is not the name of a model")
	}

	if out.profile.BaseURLFixed {
		out.BaseURL, out.PlainHTTP, out.Auth = out.profile.BaseURL, false, ""
	} else {
		// A profile with an address of its own, such as Ollama, keeps it unless
		// the person types another.
		address := in.BaseURL
		if strings.TrimSpace(address) == "" {
			address = out.profile.BaseURL
		}
		base, err := llm.CheckBaseURL(address, in.PlainHTTP)
		if errors.Is(err, llm.ErrNeedsTLS) {
			return out, userError("Use https://, or allow an unencrypted connection to a computer in your network")
		}
		if err != nil {
			return out, userError("The address must be like https://host/path, without user name, query or fragment")
		}
		out.BaseURL = base
		// Only a server of the person's own has a say in how the key is sent.
		if out.profile.ID != llm.ProfileCustom {
			in.Auth, out.Auth = "", ""
		}
		switch in.Auth {
		case "", llm.AuthBearer:
			out.Auth = ""
		case llm.AuthAPIKey:
		default:
			return out, userError("Choose how the key is sent")
		}
	}

	if llm.CloudModelName(out.Model) && (llm.Endpoint{BaseURL: out.BaseURL, PlainHTTP: out.PlainHTTP}).Local() {
		return out, errRunsElsewhere
	}

	if in.PriceIn != "" || in.PriceOut != "" {
		input, inOK := perTokenPrice(in.PriceIn)
		output, outOK := perTokenPrice(in.PriceOut)
		if !inOK || !outOK {
			return out, userError("Enter both prices in dollars per million tokens, such as 0.10")
		}
		out.typed = budget.Price{Input: input, Output: output, Known: true}
	}
	if v := in.LimitUSD; v != nil && (math.IsNaN(*v) || *v < 0 || *v > 1e6 || *v > 0 && *v < 0.01) {
		return out, userError("Enter a budget of at least $0.01, or none")
	}
	if v := in.LimitTokens; v != nil && *v < 0 {
		return out, userError("Enter a token limit, or none")
	}
	return out, nil
}

// perTokenPrice reads dollars per million tokens, rounded up to a billionth of a
// dollar per token.
func perTokenPrice(s string) (budget.Money, bool) {
	perMillion, ok := llm.ParseDollars(strings.TrimSpace(s))
	return (perMillion + 999_999) / 1_000_000, ok
}

// apply puts the input into the row. modelChanged drops the test and the price.
func (a *App) apply(p *storage.AIProvider, in *checkedInput) {
	modelChanged := p.Model != in.Model
	p.Profile, p.Name, p.BaseURL, p.PlainHTTP, p.Auth, p.Model = in.profile.ID, in.Name, in.BaseURL, in.PlainHTTP, in.Auth, in.Model
	if modelChanged {
		p.Probe = ""
	}
	switch {
	case in.typed.Known:
		p.Price, p.PriceSource, p.PriceDate = in.typed, "typed", time.Now().Format("2006-01-02")
	case modelChanged || p.PriceSource == "typed":
		p.Price, p.PriceSource, p.PriceDate = budget.Price{}, "", ""
		a.cloudAI.mu.Lock()
		listed := a.cloudAI.listed[p.ID][p.Model]
		a.cloudAI.mu.Unlock()
		if listed.Known {
			p.Price, p.PriceSource, p.PriceDate = listed, "list", time.Now().Format("2006-01-02")
		}
	}
	if in.LimitUSD != nil {
		p.LimitCost = budget.Money(math.Round(*in.LimitUSD * float64(budget.USD)))
	}
	if in.LimitTokens != nil {
		p.LimitTokens = *in.LimitTokens
	}
}

// SaveAIProvider adds or changes a provider and returns its id. A changed address
// deletes the key, the test and the agreement, a changed model the test and price.
func (a *App) SaveAIProvider(in AIProviderInput) (_ string, err error) {
	ctx, end, err := a.begin("saving an AI provider")
	if err != nil {
		return "", err
	}
	defer end(&err)
	defer a.usageChanged() // the budgets shown may be other ones now
	checked, err := a.checkInput(in)
	if err != nil {
		return "", err
	}
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()

	if in.ID == "" {
		suffix, err := randomID()
		if err != nil {
			return "", err
		}
		p := storage.AIProvider{
			ID:        checked.profile.ID + "-" + suffix[:6],
			LimitCost: storage.DefaultAILimitCost, LimitTokens: storage.DefaultAILimitTokens,
		}
		a.apply(&p, &checked)
		if _, err := a.store.SaveAIProvider(p); err != nil {
			return "", fmt.Errorf("failed to add the provider: %w", err)
		}
		logger.Log.Info("app: AI provider added", "id", p.ID, "profile", p.Profile)
		return p.ID, nil
	}

	old, err := a.provider(in.ID)
	if err != nil {
		return "", err
	}
	if old.Profile != checked.profile.ID {
		return "", userError("The kind of a provider can't be changed. Add another one")
	}
	moved := old.BaseURL != checked.BaseURL || old.PlainHTTP != checked.PlainHTTP
	if moved || old.Model != checked.Model || old.Auth != checked.Auth {
		a.stopCloudRuns(old.ID)
	}
	if moved || old.Auth != checked.Auth {
		a.ownProviderChanged()
		defer a.ownProviderChanged() // one that started meanwhile
	}
	if moved {
		if err := a.forgetOwnSetup(old.ID); err != nil {
			return "", err
		}
		// The key goes first. A row that never had one in the keychain has nothing to
		// leave behind, also where there is no keychain.
		if err := a.keyStore().Delete(ctx, keyID(&old)); err != nil && old.KeyHint != "" {
			logger.Log.Warn("app: the key could not be deleted", "provider", old.ID, "error", err)
			return "", errKeyNotDeleted
		}
		a.setSessionKey(old.ID, false)
	}
	saved, err := a.changeProvider(in.ID, func(p *storage.AIProvider) error {
		if p.Revision != old.Revision {
			return errProviderChanged
		}
		if moved {
			p.KeyHint, p.Consent, p.Probe = "", "", ""
		} else if p.Auth != checked.Auth {
			p.Probe = ""
		}
		a.apply(p, &checked)
		return nil
	})
	if err != nil {
		return "", err
	}
	if saved.Model != old.Model {
		a.engine.RetryFailedDescriptions()
	}
	return saved.ID, nil
}

// SaveAIProviderKey saves a provider's key in the keychain, or in memory until
// CullSnap closes. It is the only way a key comes in.
//
// Keep the key a plain string beside plain values: Wails prints a whole call,
// arguments included, if it can't read them or if the method panics.
func (a *App) SaveAIProviderKey(id, key string, untilQuit bool) (err error) {
	ctx, end, err := a.begin("saving an AI key")
	if err != nil {
		return err
	}
	defer end(&err)
	defer func() {
		if rec := recover(); rec != nil {
			// The value of the panic is not logged: it could hold the key.
			logger.Log.Error("app: saving an AI key panicked", "type", fmt.Sprintf("%T", rec))
			err = userError("The key could not be saved")
		}
	}()

	parsed, err := secrets.NewKey(key)
	if err != nil {
		return userError("This is not an API key: it has spaces or other characters that a key can't have")
	}
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()
	p, err := a.provider(id)
	if err != nil {
		return err
	}
	keep := secrets.InKeychain
	if untilQuit {
		keep = secrets.UntilQuit
	}
	if err := a.keyStore().Set(ctx, keyID(&p), parsed, keep); err != nil {
		logger.Log.Warn("app: the key was not saved", "provider", id, "error", err)
		if errors.Is(err, secrets.ErrUnavailable) {
			return errNoKeychain
		}
		return userError("The key could not be saved")
	}
	a.setSessionKey(id, untilQuit)
	a.ownProviderChanged()
	defer a.ownProviderChanged() // one that started meanwhile
	_, err = a.changeProvider(id, func(p *storage.AIProvider) error {
		// KeyHint says that the keychain holds a key, so that it is not forgotten
		// there when the provider goes. A key until quit leaves that one in place.
		if !untilQuit {
			if p.KeyHint = parsed.Hint(); p.KeyHint == "" {
				p.KeyHint = "-"
			}
		}
		return nil
	})
	return err
}

// AIModel is one model that a provider lists.
type AIModel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Pictures string `json:"pictures"` // "yes", "no", "unknown"
	Why      string `json:"why"`      // "cheapest", "stronger", ""
	// Dollars per million tokens, "" if unknown.
	PriceIn     string `json:"priceIn"`
	PriceOut    string `json:"priceOut"`
	PriceSource string `json:"priceSource"`
}

// providerProblem says in words what a failed request of set-up means.
func providerProblem(name string, err error) string {
	var failed *llm.Error
	if !errors.As(err, &failed) {
		return name + " could not be asked. Details are in the log"
	}
	switch failed.Kind {
	case llm.Auth:
		return name + " refused the key"
	case llm.NoCredit:
		return "Your " + name + " account has no credit left"
	case llm.NoModel:
		return name + " doesn't offer this model to your account"
	case llm.RateLimit:
		return name + " asks to wait. Try again later"
	case llm.Redirect:
		return "This address sends requests elsewhere, so CullSnap stopped"
	case llm.Unavailable, llm.Unreachable, llm.Unknown:
		return name + " is not answering"
	default:
		return name + " did not take the request"
	}
}

// errRunsElsewhere is llm.ErrRunsElsewhere in words.
var errRunsElsewhere = userError("This model does not run on this computer: it passes photos on to another one, as Ollama’s cloud models do. Choose a model that runs here")

// checkRunsHere refuses a model that only seems to run on the person's computer.
func (a *App) checkRunsHere(ctx context.Context, endpoint llm.Endpoint, p *storage.AIProvider, model string) error {
	ask := llm.CheckRunsHere
	if a.cloudAI.runsHere != nil {
		ask = a.cloudAI.runsHere
	}
	err := ask(ctx, endpoint, model)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, llm.ErrRunsElsewhere):
		logger.Log.Warn("app: a model that runs elsewhere was refused", "provider", p.ID)
		return errRunsElsewhere
	default:
		logger.Log.Warn("app: the server could not be asked about the model", "provider", p.ID, "error", err)
		return userError(providerProblem(p.Name, err))
	}
}

// ListAIModels returns every model that the provider lists.
func (a *App) ListAIModels(id string) (_ []AIModel, err error) {
	ctx, end, err := a.begin("listing AI models")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	p, err := a.provider(id)
	if err != nil {
		return nil, err
	}
	endpoint, err := a.endpoint(ctx, &p)
	if err != nil {
		return nil, err
	}
	asked, err := a.providerFor(endpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to reach the provider: %w", err)
	}
	models, err := asked.Models(ctx)
	if err != nil {
		var failed *llm.Error
		if errors.As(err, &failed) && failed.Kind == llm.NoModel && p.Profile == llm.ProfileCustom {
			return []AIModel{}, nil // some servers have no list
		}
		logger.Log.Warn("app: the models could not be listed", "provider", id, "error", err)
		return nil, userError(providerProblem(p.Name, err))
	}

	why := map[string]string{}
	for _, s := range endpoint.Profile.Suggested {
		why[s.ID] = s.Why
	}
	listed := map[string]budget.Price{}
	out := make([]AIModel, 0, len(models))
	for _, m := range models {
		if endpoint.Local() && llm.CloudModelName(m.ID) {
			continue // see llm.ErrRunsElsewhere
		}
		price := llm.ResolvePrice(endpoint, m.ID, budget.Price{}, m.Price)
		// A model that only turns text into numbers can't read a photo, and the
		// lists of some programs don't say so.
		if m.Pictures == llm.TriUnknown && strings.Contains(strings.ToLower(m.ID), "embed") {
			m.Pictures = llm.TriNo
		}
		model := AIModel{ID: m.ID, Name: m.Name, Pictures: m.Pictures.String(), Why: why[m.ID], PriceSource: string(price.Source)}
		if price.Known {
			model.PriceIn, model.PriceOut = dollarsPerMillion(price.Input), dollarsPerMillion(price.Output)
		}
		if m.Price.Known {
			listed[m.ID] = m.Price
		}
		out = append(out, model)
	}
	a.cloudAI.mu.Lock()
	if a.cloudAI.listed == nil {
		a.cloudAI.listed = map[string]map[string]budget.Price{}
	}
	a.cloudAI.listed[id] = listed
	a.cloudAI.mu.Unlock()
	return out, nil
}

// AITestResult is the outcome of the connection test.
type AITestResult struct {
	Works   bool    `json:"works"`
	Seconds float64 `json:"seconds"`
	Problem string  `json:"problem"` // why it does not work
	// Kind is the part of the set-up that has to be changed: "key", "model",
	// "budget", "provider" (its address), or "" for none of them.
	Kind string `json:"kind"`
	// Quote is the provider's own words, for this dialog only.
	Quote string `json:"quote"`
}

// testHold is one reservation of the connection test.
type testHold struct {
	hold  *budget.Hold
	price budget.Price
}

func (h testHold) Settle(u llm.Usage) error {
	amount := u.BilledPrice(h.price).Of(u.Input, u.Output)
	if u.HasCost {
		amount.Cost = u.Cost
	}
	return h.hold.Settle(amount, 0)
}
func (h testHold) Release() error { return h.hold.Release() }
func (h testHold) Keep() error    { return h.hold.Keep() }

// monthLimits puts the month's budget of a provider into limits: money where the
// price is known, tokens only where it is not, nothing on this computer.
func monthLimits(l *budget.Limits, p *storage.AIProvider, price llm.Price) {
	switch {
	case price.Source == llm.PriceLocal:
	case !price.Known:
		l.MonthTokens = p.LimitTokens
	case price.Input > 0 || price.Output > 0:
		l.MonthCost = p.LimitCost
	}
}

// TestAIProvider sends a drawing, never a photo, to find out whether the key and
// model work. It costs a little and counts in the month's budget.
func (a *App) TestAIProvider(id string) (_ AITestResult, err error) {
	ctx, end, err := a.begin("testing an AI provider")
	if err != nil {
		return AITestResult{}, err
	}
	defer end(&err)
	p, err := a.provider(id)
	if err != nil {
		return AITestResult{}, err
	}
	if p.Model == "" {
		return AITestResult{}, userError("Choose a model first")
	}
	endpoint, err := a.endpoint(ctx, &p)
	if err != nil {
		return AITestResult{}, err
	}
	if err := a.checkRunsHere(ctx, endpoint, &p, p.Model); err != nil {
		return AITestResult{}, err
	}
	asked, err := a.providerFor(endpoint)
	if err != nil {
		return AITestResult{}, fmt.Errorf("failed to reach the provider: %w", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.cloudAI.mu.Lock()
	if a.cloudAI.test != nil {
		a.cloudAI.test()
	}
	a.cloudAI.test = cancel
	a.cloudAI.testNo++
	number := a.cloudAI.testNo
	a.cloudAI.mu.Unlock()
	defer func() {
		a.cloudAI.mu.Lock()
		defer a.cloudAI.mu.Unlock()
		if a.cloudAI.testNo == number {
			a.cloudAI.test = nil
		}
	}()

	runID, err := randomID()
	if err != nil {
		return AITestResult{}, err
	}
	price := priceOf(&p, endpoint.Profile)
	run, err := budget.NewRun(a.ledger(), budget.Entry{RunID: runID, ProviderID: p.ID, ProviderName: p.Name, Model: p.Model},
		price.Price, func() (budget.Limits, error) {
			fresh, err := a.provider(id)
			l := budget.Limits{RunTokens: testRunTokens}
			monthLimits(&l, &fresh, price)
			return l, err
		})
	if err != nil {
		return AITestResult{}, err
	}
	probe, err := llm.Test(ctx, asked, p.Model, endpoint.Profile.Dialect, func(ctx context.Context, in, out int64) (llm.Reservation, error) {
		hold, err := run.Reserve(ctx, "test", in, out)
		if err != nil {
			return nil, err
		}
		return testHold{hold: hold, price: price.Price}, nil
	})
	if ctx.Err() != nil {
		return AITestResult{}, userError("The test was cancelled")
	}
	if err != nil {
		logger.Log.Info("app: the connection test failed", "provider", id, "error", err)
		return a.failedTest(&p, err), nil
	}

	encoded, err := json.Marshal(probe)
	if err != nil {
		return AITestResult{}, fmt.Errorf("failed to store the test: %w", err)
	}
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()
	if _, err := a.changeProvider(id, func(fresh *storage.AIProvider) error {
		if fresh.Model != p.Model || fresh.BaseURL != p.BaseURL || fresh.Auth != p.Auth {
			return errProviderChanged
		}
		fresh.Probe = string(encoded)
		return nil
	}); err != nil {
		return AITestResult{}, err
	}
	return AITestResult{Works: true, Seconds: probe.Seconds}, nil
}

// failedTest words a failed test, and forgets an earlier result that no longer holds.
func (a *App) failedTest(p *storage.AIProvider, err error) AITestResult {
	var failed *llm.Error
	result := AITestResult{}
	gone := false
	switch {
	case errors.Is(err, budget.ErrLimit):
		result.Problem, result.Kind = "This month's budget is used up, so the test was not sent", "budget"
	case errors.Is(err, llm.ErrCantSee):
		result.Problem, result.Kind, gone = "This model doesn't seem to see pictures", "model", true
	case errors.Is(err, llm.ErrUnreadable):
		result.Problem, result.Kind, gone = "The model's answer can't be read. Try another model", "model", true
	default:
		result.Problem = providerProblem(p.Name, err)
		if errors.As(err, &failed) {
			result.Quote, result.Kind = failed.Detail(), partToChange(failed.Kind)
			gone = failed.Kind == llm.Auth || failed.Kind == llm.NoModel || failed.Kind == llm.BadRequest
		}
	}
	if gone && p.Probe != "" {
		a.cloudAI.edit.Lock()
		defer a.cloudAI.edit.Unlock()
		if _, err := a.changeProvider(p.ID, func(fresh *storage.AIProvider) error {
			fresh.Probe = ""
			return nil
		}); err != nil {
			logger.Log.Warn("app: the earlier test could not be dropped", "provider", p.ID, "error", err)
		}
	}
	return result
}

// partToChange is the Kind of a test that a provider's answer failed.
func partToChange(kind llm.Kind) string {
	switch kind {
	case llm.Auth, llm.NoCredit:
		return "key"
	case llm.NoModel:
		return "model"
	case llm.Redirect:
		return "provider"
	}
	return ""
}

// CancelAITest ends a running connection test, for when its sheet closes.
func (a *App) CancelAITest() (err error) {
	_, end, err := a.begin("cancelling an AI test")
	if err != nil {
		return err
	}
	defer end(&err)
	a.cloudAI.mu.Lock()
	defer a.cloudAI.mu.Unlock()
	if a.cloudAI.test != nil {
		a.cloudAI.test()
	}
	return nil
}

// AIConsentSample is a photo exactly as it would be sent.
type AIConsentSample struct {
	Src    string `json:"src"` // a data URL
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Bytes  int    `json:"bytes"`
}

// AIConsentRequest is what the person is asked to agree to. Sent, NotSent and
// Notes are keys of texts in the window.
type AIConsentRequest struct {
	Version     int              `json:"version"`
	Name        string           `json:"name"`
	Host        string           `json:"host"`
	Local       bool             `json:"local"`
	PrivacyPage string           `json:"privacyPage"`
	Sent        []string         `json:"sent"`
	NotSent     []string         `json:"notSent"`
	Notes       []string         `json:"notes"`
	Sample      *AIConsentSample `json:"sample,omitempty"`
}

// GetAIConsent returns what sending to a provider means, with photoPath as the
// sample if it is a photo of an open folder. "" leaves the sample out.
func (a *App) GetAIConsent(id, photoPath string) (_ AIConsentRequest, err error) {
	ctx, end, err := a.begin("AI consent")
	if err != nil {
		return AIConsentRequest{}, err
	}
	defer end(&err)
	p, err := a.provider(id)
	if err != nil {
		return AIConsentRequest{}, err
	}
	profile, err := profileOf(&p)
	if err != nil {
		return AIConsentRequest{}, err
	}
	request := AIConsentRequest{
		Version: consentVersion, Name: p.Name, Host: hostOf(&p),
		Local: addressOf(&p, profile).Local(), PrivacyPage: profile.PrivacyPage,
		Sent:    []string{"picture", "measurements", "earlierScores", "instructions"},
		NotSent: []string{"original", "names", "dateAndPlace", "camera", "people"},
		Notes:   profile.Notes,
	}
	request.Sample, err = a.sampleCopy(ctx, photoPath)
	if err != nil {
		return AIConsentRequest{}, err
	}
	return request, nil
}

// sampleCopy is a photo of an open folder as it would be sent, for a sheet that
// asks before anything is. It is nil for "", a video and a photo that can't be
// read.
func (a *App) sampleCopy(ctx context.Context, photoPath string) (*AIConsentSample, error) {
	if photoPath == "" {
		return nil, nil
	}
	// Else this would hand out a picture of any image on the disk.
	if a.PathAllowed == nil || !a.PathAllowed(photoPath) {
		return nil, fmt.Errorf("%s is not in a folder that is open", photoPath)
	}
	if scanner.IsVideoExt(strings.ToLower(filepath.Ext(photoPath))) || a.thumbCache == nil {
		return nil, nil
	}
	picture, err := outbound.Make(ctx, a.thumbCache.LoadForAnalysis, photoPath, outbound.LongEdge)
	if err != nil {
		logger.Log.Warn("app: no sample to show", "path", photoPath, "error", err)
		return nil, nil
	}
	return &AIConsentSample{
		Src:   "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(picture.JPEG),
		Width: picture.Width, Height: picture.Height, Bytes: len(picture.JPEG),
	}, nil
}

// AgreeToAIProvider records that the person agreed to send photos to a provider.
// version is that of the text they saw, host the address it named.
func (a *App) AgreeToAIProvider(id string, version int, host string) (err error) {
	_, end, err := a.begin("AI agreement")
	if err != nil {
		return err
	}
	defer end(&err)
	if version != consentVersion {
		return userError("The text has changed. Read it again")
	}
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()
	_, err = a.changeProvider(id, func(p *storage.AIProvider) error {
		if host != hostOf(p) {
			return userError("The provider's address has changed. Read the text again")
		}
		encoded, err := json.Marshal(consentRecord{
			Version: consentVersion, Pictures: outbound.ContentVersion, Host: hostOf(p), At: time.Now().Unix(),
		})
		p.Consent = string(encoded)
		return err
	})
	return err
}

// WithdrawAIConsent takes the agreement back, stops a run to the provider and, if
// it describes photos, chooses this computer instead.
func (a *App) WithdrawAIConsent(id string) (err error) {
	_, end, err := a.begin("AI agreement withdrawal")
	if err != nil {
		return err
	}
	defer end(&err)
	a.stopCloudRuns(id) // first, without waiting for another change
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()
	if a.config().AIProvider == id {
		if err := a.setActiveProvider(localAIProvider); err != nil {
			return err
		}
	}
	_, err = a.changeProvider(id, func(p *storage.AIProvider) error {
		p.Consent = ""
		return nil
	})
	a.stopCloudRuns(id) // one that started meanwhile
	if err != nil {
		return err
	}
	return a.forgetOwnConsent(id)
}

// UseAIProvider chooses who describes photos: a provider that was tested and
// agreed to, or "local" for this computer.
func (a *App) UseAIProvider(id string) (err error) {
	_, end, err := a.begin("choosing an AI provider")
	if err != nil {
		return err
	}
	defer end(&err)
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()
	if id != localAIProvider {
		p, err := a.provider(id)
		if err != nil {
			return err
		}
		if _, tested := probeOf(&p); !tested || !consented(&p) {
			return errNotReadyProvider
		}
	}
	previous := a.config().AIProvider
	if previous == id {
		return nil
	}
	if err := a.setActiveProvider(id); err != nil {
		return err
	}
	if previous != localAIProvider {
		a.stopCloudRuns(previous)
	}
	a.engine.RetryFailedDescriptions() // another model may manage
	return nil
}

// RemoveAIProvider deletes the provider's key and then the provider. What it was
// used for stays.
func (a *App) RemoveAIProvider(id string) (err error) {
	ctx, end, err := a.begin("removing an AI provider")
	if err != nil {
		return err
	}
	defer end(&err)
	defer a.usageChanged() // the budgets shown may be other ones now
	a.stopCloudRuns(id)
	a.cloudAI.edit.Lock()
	defer a.cloudAI.edit.Unlock()
	p, err := a.provider(id)
	if err != nil {
		return err
	}
	// Without a keychain Delete fails, also for a key until quit: that one is gone
	// from memory all the same.
	if err := a.keyStore().Delete(ctx, keyID(&p)); err != nil && p.KeyHint != "" {
		logger.Log.Warn("app: the key could not be deleted", "provider", id, "error", err)
		return errKeyNotDeleted
	}
	a.setSessionKey(id, false)
	if a.config().AIProvider == id {
		if err := a.setActiveProvider(localAIProvider); err != nil {
			return err
		}
	}
	if err := a.store.DeleteAIProvider(id); err != nil {
		return fmt.Errorf("failed to remove the provider: %w", err)
	}
	a.stopCloudRuns(id) // one that started meanwhile
	a.cloudAI.mu.Lock()
	delete(a.cloudAI.listed, id)
	a.cloudAI.mu.Unlock()
	return nil
}
