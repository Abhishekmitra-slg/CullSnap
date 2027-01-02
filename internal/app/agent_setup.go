package app

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/find"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"fmt"
	"log/slog"
)

// The states of an assistant, as Settings shows it.
const (
	assistantAvailable = "available" // not added
	assistantInstalled = "installed"
	// assistantOutdated is added but has to be installed again: CullSnap pins
	// another version now, its terms changed, or its files are gone.
	assistantOutdated = "outdated"
	assistantFound    = "found" // one the person installed themselves
	// assistantMissing was found or added by its command, and its program can't
	// be started any more.
	assistantMissing = "missing"
	// assistantUnsafe has a program that other users of the computer can change.
	assistantUnsafe = "unsafe"
)

const (
	errUnknownAssistant = userError("There is no such assistant")
	errInstallHeld      = userError("CullSnap can't install this assistant for you yet")
	errInstallNotHere   = userError("CullSnap can't install this assistant on this system")
	errAgreementOld     = userError("The terms changed. Read them again before installing")
	errSetupBusy        = userError("Wait until the other assistant is installed or removed")
	errInstallStopped   = userError("Installing was stopped")
	errInstallFailed    = userError("Installing did not work. Check your connection and free space, then try again")
	errInstallFirst     = userError("Install this assistant first")
	errStillRunning     = userError("The assistant did not stop in time. Try again")
	errRemoveFailed     = userError("Some of the assistant's files could not be deleted. Remove it again")
	errNotFound         = userError("Look for the assistant again")
	errTooOld           = userError("This version is too old. Update the assistant, then look again")
	errProgramGone      = userError("The assistant's program is not where it was. Add it again in Settings")
	errProgramUnsafe    = userError("Other users of this computer can change the assistant's program, so CullSnap does not start it")
	errNotAProgram      = userError("This is not a program CullSnap can start")
	errTooManyArguments = userError("The command is too long")
	errSheetChanged     = userError("What the assistant sees has changed. Read it again")
)

// AgentInfo is one assistant that CullSnap knows.
type AgentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Publisher string `json:"publisher"`
	// SendsTo is the company that gets what the assistant sees.
	SendsTo string `json:"sendsTo"`
	Version string `json:"version"`
	State   string `json:"state"`
	// SetUp says that a conversation can be started.
	SetUp bool `json:"setUp"`
	// Held is set for an assistant whose install CullSnap leaves to the person,
	// and Offered for one that it can install on this system.
	Held    bool `json:"held"`
	Offered bool `json:"offered"`
	// Leftovers says that files lie there although the assistant is not added,
	// as after a removal that could not delete them. Removing again does.
	Leftovers bool `json:"leftovers"`
	// Path is of one the person installed themselves, and Updated that its
	// program changed since it was added.
	Path    string `json:"path"`
	Updated bool   `json:"updated"`
	// TooOld, NewerThanTried and VersionUnknown are as FoundAgent's, for the
	// version a found one has now.
	TooOld         bool `json:"tooOld"`
	NewerThanTried bool `json:"newerThanTried"`
	VersionUnknown bool `json:"versionUnknown"`
	// Custom was added by its command: CullSnap knows nothing of it.
	Custom bool `json:"custom"`
}

// AgentAgreement is what the person reads before CullSnap installs an assistant,
// or to install it themselves. Its texts and links are the maker's.
type AgentAgreement struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Publisher  string         `json:"publisher"`
	Version    string         `json:"version"`
	Agreement  string         `json:"agreement"` // what InstallAgent is told
	Summary    string         `json:"summary"`
	License    string         `json:"license"`
	Links      []catalog.Link `json:"links"`
	DownloadMB int            `json:"downloadMB"`
	DiskMB     int            `json:"diskMB"`
	Folder     string         `json:"folder"`
	// Command installs it by hand. CullSnap never runs it.
	Command string `json:"command"`
	Needs   string `json:"needs"`
	Held    bool   `json:"held"`
	Offered bool   `json:"offered"`
}

// installer is the one installer of the app, as it lets one change of the
// installed files happen at a time.
func (a *App) installer() (assistantInstaller, error) {
	layout, err := a.layout()
	if err != nil {
		return nil, err
	}
	known, err := a.assistantCatalog()
	if err != nil {
		return nil, fmt.Errorf("failed to read the list of assistants: %w", err)
	}
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	if a.agents.install == nil {
		a.agents.install = install.New(known, layout.Runtime)
	}
	return a.agents.install, nil
}

// knownAssistant returns the catalog's entry of an assistant.
func (a *App) knownAssistant(id string) (catalog.Agent, error) {
	known, err := a.assistantCatalog()
	if err != nil {
		return catalog.Agent{}, fmt.Errorf("failed to read the list of assistants: %w", err)
	}
	entry, ok := known.Agent(id)
	if !ok {
		return catalog.Agent{}, errUnknownAssistant
	}
	return entry, nil
}

// GetAgents lists the assistants CullSnap knows and what the person has of each.
func (a *App) GetAgents() (agents []AgentInfo, err error) {
	_, end, err := a.beginAgents("listing assistants")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	known, err := a.assistantCatalog()
	if err != nil {
		return nil, fmt.Errorf("failed to read the list of assistants: %w", err)
	}
	installer, err := a.installer()
	if err != nil {
		return nil, err
	}
	agents = []AgentInfo{}
	for i := range known.Agents {
		entry := &known.Agents[i]
		added, found, err := a.store.Agent(entry.ID)
		if err != nil {
			return nil, err
		}
		offered, current, files := installer.State(entry.ID)
		_, held := install.Held(entry.ID)
		info := AgentInfo{
			ID: entry.ID, Name: entry.Name, Publisher: entry.Publisher, SendsTo: entry.SendsTo,
			Version: entry.Install.Version, State: assistantAvailable, Held: held, Offered: offered,
		}
		if found && added.Source == storage.AgentFound {
			ownState(&info, added)
			if info.State == assistantFound {
				now := described(entry, find.Program{Version: find.Version(added.Path, packageName(entry))})
				info.TooOld, info.NewerThanTried, info.VersionUnknown = now.TooOld, now.NewerThanTried, now.VersionUnknown
			}
		}
		if found && added.Source == storage.AgentInstalled {
			info.State = assistantOutdated
			if current && added.AgreementVersion == entry.Agreement.Version {
				info.State = assistantInstalled
			}
		}
		info.Leftovers = files && info.State == assistantAvailable
		info.SetUp = (info.State == assistantInstalled || info.State == assistantFound) &&
			a.consented(added)
		agents = append(agents, info)
	}
	stored, err := a.store.Agents()
	if err != nil {
		return nil, err
	}
	for i := range stored {
		added := stored[i]
		if added.Source != storage.AgentCustom {
			continue
		}
		info := AgentInfo{ID: added.ID, Name: customEntry(added).Name, Custom: true}
		ownState(&info, added)
		info.SetUp = info.State == assistantFound && a.consented(added)
		agents = append(agents, info)
	}
	return agents, nil
}

// GetAgentAgreement returns the maker's terms of an assistant and what
// installing it takes.
func (a *App) GetAgentAgreement(id string) (agreement *AgentAgreement, err error) {
	_, end, err := a.beginAgents("reading an assistant's terms")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	entry, err := a.knownAssistant(id)
	if err != nil {
		return nil, err
	}
	installer, err := a.installer()
	if err != nil {
		return nil, err
	}
	offered, _, _ := installer.State(id)
	downloadMB, diskMB, dir := installer.Sizes(id)
	_, held := install.Held(id)
	return &AgentAgreement{
		ID: entry.ID, Name: entry.Name, Publisher: entry.Publisher, Version: entry.Install.Version,
		Agreement: entry.Agreement.Version, Summary: entry.Agreement.Summary, License: entry.Agreement.Text,
		Links: entry.Agreement.Links, DownloadMB: downloadMB, DiskMB: diskMB, Folder: dir,
		Command: entry.Manual.Command, Needs: entry.Manual.Needs, Held: held, Offered: offered,
	}, nil
}

// InstallAgent installs an assistant after the person accepted its maker's terms,
// of which agreement is the version. It shows as a job that can be stopped. It is
// not a yes to sending photos, see EnableAgent.
func (a *App) InstallAgent(id, agreement string) (err error) {
	ctx, end, err := a.beginAgents("installing an assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	entry, err := a.knownAssistant(id)
	if err != nil {
		return err
	}
	installer, err := a.installer()
	if err != nil {
		return err
	}
	// Refused before a job shows.
	switch offered, _, _ := installer.State(id); {
	case heldInstall(id):
		return errInstallHeld
	case agreement != entry.Agreement.Version:
		return errAgreementOld
	case !offered:
		return errInstallNotHere
	}
	if !a.agents.changing.CompareAndSwap(false, true) {
		return errSetupBusy
	}
	defer a.agents.changing.Store(false)
	// Its files are replaced, which a running program would not survive.
	if err := a.endConversationWith(ctx, id); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	job := a.jobs.Start(jobAssistantInstall, "", unitBytes, cancel)
	defer job.Finish(ctx, &err)
	err = installer.Install(ctx, id, agreement, func(done, total int64) { job.Progress(done, total, entry.Name) })
	// The error first: a stop that comes once the files are in place is too late,
	// and they must not lie there unrecorded.
	switch {
	case err != nil && ctx.Err() != nil:
		return errInstallStopped
	case err != nil:
		logger.Log.Warn("app: failed to install an assistant", slog.String("assistant", id), slog.Any("error", err))
		return errInstallFailed
	}
	if err := a.store.SetAgentInstalled(id, agreement); err != nil {
		return err
	}
	a.agents.fresh.Store(id, true)
	job.End(nil) // done, also if a stop was pressed meanwhile
	// What an earlier pin left behind. No program runs from those folders.
	if err := installer.CleanUp(); err != nil {
		logger.Log.Warn("app: failed to remove old versions of assistants", slog.Any("error", err))
	}
	return nil
}

func heldInstall(id string) bool {
	_, held := install.Held(id)
	return held
}

// endConversationWith ends a running conversation with the assistant.
func (a *App) endConversationWith(ctx context.Context, id string) error {
	manager := a.conversationManager()
	if manager == nil {
		return nil
	}
	stop, cancel := endingContext(ctx)
	defer cancel()
	if a.agents.stopWithin > 0 {
		stop, cancel = context.WithTimeout(stop, a.agents.stopWithin)
		defer cancel()
	}
	if err := manager.StopIf(stop, id); err != nil {
		logger.Log.Warn("app: failed to end the assistant", slog.String("assistant", id), slog.Any("error", err))
		return errStillRunning
	}
	return nil
}

// RemoveAgent takes back every yes given for an assistant, ends a conversation
// with it and deletes what CullSnap installed. Its suggestions and the
// assistant's own data elsewhere stay.
func (a *App) RemoveAgent(id string) (err error) {
	ctx, end, err := a.beginAgents("removing an assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	// One added by its command has no entry in the catalog and no files of
	// CullSnap's.
	_, unknown := a.knownAssistant(id)
	if unknown != nil {
		added, found, err := a.store.Agent(id)
		if err != nil {
			return err
		}
		if !found || added.Source != storage.AgentCustom {
			return unknown
		}
	}
	installer, err := a.installer()
	if err != nil {
		return err
	}
	if !a.agents.changing.CompareAndSwap(false, true) {
		return errSetupBusy
	}
	defer a.agents.changing.Store(false)
	// The yes first: from here on no program of it can be prepared.
	if err := a.store.DeleteAgent(id); err != nil {
		return err
	}
	a.agents.fresh.Delete(id)
	// Both are tried: files must not stay because the program was slow to end.
	ended := a.endConversationWith(ctx, id)
	if unknown != nil {
		return ended
	}
	if err := installer.Remove(id); err != nil {
		logger.Log.Warn("app: failed to remove an assistant", slog.String("assistant", id), slog.Any("error", err))
		return errRemoveFailed
	}
	return ended
}

// EnableAgent records the person's yes to what the assistant sees, which its
// setup sheet showed in the version consent.
func (a *App) EnableAgent(id string, consent int) (err error) {
	_, end, err := a.beginAgents("setting up an assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	if consent != agent.ConsentVersion {
		return errSheetChanged
	}
	added, found, err := a.store.Agent(id)
	if err != nil {
		return err
	}
	if !found {
		return errInstallFirst
	}
	var info AgentInfo
	if added.Source == storage.AgentInstalled {
		entry, err := a.knownAssistant(id)
		if err != nil {
			return err
		}
		installer, err := a.installer()
		if err != nil {
			return err
		}
		if _, current, _ := installer.State(id); !current || added.AgreementVersion != entry.Agreement.Version {
			return errInstallFirst
		}
	} else {
		switch ownState(&info, added); info.State {
		case assistantUnsafe:
			return errProgramUnsafe
		case assistantMissing:
			return errProgramGone
		}
	}
	if added.Source == storage.AgentInstalled && a.hasLock() {
		consent += lockPromised
	}
	return a.store.SetAgentConsent(id, consent)
}
