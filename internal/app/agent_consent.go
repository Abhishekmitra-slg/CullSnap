package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/find"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/storage"
	"fmt"
)

// AgentConsent is what the person reads before an assistant gets to see their
// photos. Its yes is given with Version to EnableAgent, AddFoundAgent or
// AddCustomAgent.
type AgentConsent struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	// Publisher and SendsTo are "" where CullSnap doesn't know them.
	Publisher string `json:"publisher"`
	SendsTo   string `json:"sendsTo"`
	// Sees are the lines of what it gets to see; the window has their words.
	Sees []string `json:"sees"`
	// CanStill and StillSends are about the assistant's own program.
	CanStill   string `json:"canStill"`
	StillSends string `json:"stillSends"`
	// Locked says that the system keeps the program from the person's files.
	Locked bool `json:"locked"`
	// Custom was added by its command, so nothing of it is switched off.
	Custom bool `json:"custom"`
	// Unchecked is a version that the switching off was not tried with.
	Unchecked bool `json:"unchecked"`
	// StoredKeys says that API keys lie in the keychain, which a program that can
	// run commands may be able to read.
	StoredKeys bool             `json:"storedKeys"`
	Sample     *AIConsentSample `json:"sample,omitempty"`
}

// GetAgentConsent returns what setting up an assistant means, with photoPath as
// the sample if it is a photo of an open folder. "" leaves the sample out. id is
// that of an assistant, or of a program that was found or chosen and is not
// added yet.
func (a *App) GetAgentConsent(id, photoPath string) (consent *AgentConsent, err error) {
	ctx, end, err := a.beginAgents("reading what an assistant sees")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	consent, err = a.assistantProgram(id)
	if err != nil {
		return nil, err
	}
	tools, err := actions.Default(agentLibrary{a})
	if err != nil {
		return nil, fmt.Errorf("failed to list the assistant's tools: %w", err)
	}
	consent.Version, consent.Sees = agent.ConsentVersion, tools.Seen()
	if consent.StoredKeys, err = a.hasStoredKeys(); err != nil {
		return nil, err
	}
	consent.Sample, err = a.sampleCopy(ctx, photoPath)
	if err != nil {
		return nil, err
	}
	return consent, nil
}

// assistantProgram fills what the sheet says of the program behind an id.
func (a *App) assistantProgram(id string) (*AgentConsent, error) {
	a.agents.mu.Lock()
	offered, isOffer := a.agents.found[id]
	a.agents.mu.Unlock()
	if isOffer {
		if offered.Agent == "" {
			return &AgentConsent{Name: offered.Name, Custom: true}, nil
		}
		entry, err := a.knownAssistant(offered.Agent)
		if err != nil {
			return nil, err
		}
		return knownConsent(&entry, offered.unchecked()), nil
	}
	added, found, err := a.store.Agent(id)
	if err != nil {
		return nil, err
	}
	if found && added.Source == storage.AgentCustom {
		return &AgentConsent{Name: customEntry(added).Name, Custom: true}, nil
	}
	entry, err := a.knownAssistant(id)
	if err != nil {
		return nil, err
	}
	unchecked := false
	// Only what CullSnap installs is locked in, as only its folders are known.
	// One that is not added yet is installed, unless its install is held back.
	_, held := install.Held(entry.ID)
	installs := added.Source == storage.AgentInstalled
	if !found {
		installs = !held
	}
	if found && added.Source == storage.AgentFound {
		now := described(&entry, find.Program{Version: find.Version(added.Path, packageName(&entry))})
		unchecked = now.unchecked()
	}
	consent := knownConsent(&entry, unchecked)
	consent.Locked = installs && a.hasLock()
	return consent, nil
}

func knownConsent(entry *catalog.Agent, unchecked bool) *AgentConsent {
	consent := &AgentConsent{
		Name: entry.Name, Publisher: entry.Publisher, SendsTo: entry.SendsTo,
		CanStill: entry.Lockdown.CanStill, Unchecked: unchecked,
	}
	if entry.Lockdown.StillSends != nil {
		consent.StillSends = entry.Lockdown.StillSends.Text
	}
	return consent
}

// hasStoredKeys says whether a key of a provider lies in the keychain, also one
// that another key held until quit stands in front of.
func (a *App) hasStoredKeys() (bool, error) {
	providers, err := a.store.ListAIProviders()
	if err != nil {
		return false, err
	}
	for i := range providers {
		if providers[i].KeyHint != "" {
			return true, nil
		}
	}
	return false, nil
}
