package app

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/find"
	"cullsnap/internal/logger"
	"cullsnap/internal/paths"
	"cullsnap/internal/storage"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Assistants the person installed themselves: found on the computer, or added by
// their command.

const (
	customPrefix = "custom-"
	// The bounds of a command added by hand.
	maxArguments = 32
	maxArgument  = 2000
)

// FoundAgent is a program that can be added. The window adds it by ID, so that
// it can't name a program itself.
type FoundAgent struct {
	ID string `json:"id"`
	// Agent is the id of the assistant it is, "" for a program the person chose.
	Agent   string `json:"agent"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Version string `json:"version"` // "" when no file says it
	// TooOld can't be added. NewerThanTried is a release that CullSnap has not
	// checked for switching off the assistant's own tools.
	TooOld         bool `json:"tooOld"`
	NewerThanTried bool `json:"newerThanTried"`
}

// foundProgram is what stands behind the id of a FoundAgent.
type foundProgram struct {
	FoundAgent
	program find.Program
}

// customEntry is what is known of an assistant added by its command: nothing but
// that. Without a rule to recognise CullSnap's tools, every permission it asks
// for is refused.
func customEntry(added storage.Agent) catalog.Agent {
	name := strings.TrimSuffix(filepath.Base(added.Path), filepath.Ext(added.Path))
	return catalog.Agent{ID: added.ID, Name: name, SignIn: catalog.SignIn{Kind: "agent"}}
}

// ownState says whether the program of an assistant the person installed can
// still be started, and whether it changed since it was added.
func ownState(info *AgentInfo, added storage.Agent) {
	info.Path = added.Path
	program, err := find.Check(added.Path)
	// Only the file that was added: a path that now leads elsewhere is another
	// program, which the person has to add.
	if err != nil || program.Path != added.Path {
		info.State = assistantMissing
		return
	}
	info.State = assistantFound
	info.Updated = program.Size != added.ProgramSize || program.Modified != added.ProgramModified
}

// program returns what starts an added assistant, after checking it, and the
// variables its environment is made from.
func (a *App) program(ctx context.Context, added storage.Agent, entry catalog.Agent) (agent.Installed, []string, error) {
	if added.Source == storage.AgentInstalled {
		verify := a.agents.verify
		if verify == nil {
			installer, err := a.installer()
			if err != nil {
				return agent.Installed{}, nil, err
			}
			verify = installer.Verify
		}
		program, err := verify(ctx, added.ID)
		if err != nil {
			return agent.Installed{}, nil, fmt.Errorf("failed to check the assistant's files: %w", err)
		}
		return agent.Installed{Path: program.Path, Args: program.Args}, os.Environ(), nil
	}
	program, err := find.Check(added.Path)
	switch {
	case errors.Is(err, find.ErrUnsafe):
		return agent.Installed{}, nil, errProgramUnsafe
	case err != nil || program.Path != added.Path:
		logger.Log.Debug("app: an assistant's program is gone", slog.String("assistant", added.ID), slog.Any("error", err))
		return agent.Installed{}, nil, errProgramGone
	}
	args := entry.Launch.Args
	if added.Source == storage.AgentCustom {
		args = added.Args
	}
	return agent.Installed{Path: added.Path, Args: slices.Clone(args)}, a.withSearchPath(ctx, os.Environ()), nil
}

// loginSearchPath is the PATH of the person's login shell, asked once.
func (a *App) loginSearchPath(ctx context.Context) string {
	a.agents.mu.Lock()
	done, path := a.agents.searchPathDone, a.agents.searchPath
	a.agents.mu.Unlock()
	if done {
		return path
	}
	path, err := agent.LoginShellVariable(ctx, "PATH")
	if err != nil {
		logger.Log.Debug("app: the login shell did not say its PATH", slog.Any("error", err))
		return "" // asked again next time
	}
	a.agents.mu.Lock()
	a.agents.searchPath, a.agents.searchPathDone = path, true
	a.agents.mu.Unlock()
	return path
}

// withSearchPath adds the login shell's PATH: an app started from the Dock has a
// short one, and the programs of npm need node.
func (a *App) withSearchPath(ctx context.Context, variables []string) []string {
	login := a.loginSearchPath(ctx)
	if login == "" {
		return variables
	}
	own := os.Getenv("PATH")
	return append(slices.Clone(variables), "PATH="+strings.TrimSuffix(login+string(os.PathListSeparator)+own, string(os.PathListSeparator)))
}

// offer keeps a program under a new id for the window.
func (a *App) offer(found FoundAgent, program find.Program) FoundAgent {
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	if a.agents.found == nil {
		a.agents.found = map[string]foundProgram{}
	}
	a.agents.offered++
	found.ID = "p" + strconv.Itoa(a.agents.offered)
	a.agents.found[found.ID] = foundProgram{FoundAgent: found, program: program}
	return found
}

// FindAgents looks for assistants that are already on this computer. It starts
// none of them.
func (a *App) FindAgents() (agents []FoundAgent, err error) {
	ctx, end, err := a.beginAgents("looking for assistants")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	known, err := a.assistantCatalog()
	if err != nil {
		return nil, fmt.Errorf("failed to read the list of assistants: %w", err)
	}
	dirs := a.agents.places
	if dirs == nil {
		home, err := paths.Home()
		if err != nil {
			logger.Log.Debug("app: no home folder to look in", slog.Any("error", err))
		}
		dirs = find.Places(home, os.Getenv("PATH"), a.loginSearchPath(ctx))
	}
	agents = []FoundAgent{}
	for i := range known.Agents {
		entry := &known.Agents[i]
		for _, program := range find.Search(dirs, entry.Find.Commands, packageDir(entry)) {
			found := FoundAgent{Agent: entry.ID, Name: entry.Name, Path: program.Path, Version: program.Version}
			if program.Version != "" {
				found.TooOld = entry.Find.MinVersion != "" && find.Compare(program.Version, entry.Find.MinVersion) < 0
				found.NewerThanTried = entry.Lockdown.CheckedUpTo != "" &&
					find.Compare(program.Version, entry.Lockdown.CheckedUpTo) > 0
			}
			agents = append(agents, a.offer(found, program))
		}
	}
	return agents, nil
}

// packageDir is where an npm assistant's package lies below node_modules' parent.
func packageDir(entry *catalog.Agent) string {
	parts := strings.Split(path.Clean(entry.Launch.Entry), "/")
	switch {
	case len(parts) > 2 && parts[0] == "node_modules" && strings.HasPrefix(parts[1], "@"):
		return path.Join(parts[:3]...)
	case len(parts) > 1 && parts[0] == "node_modules":
		return path.Join(parts[:2]...)
	}
	return ""
}

// AddFoundAgent adds a program that FindAgents offered, after the person agreed
// to what it sees, as the setup sheet showed it in the version consent.
func (a *App) AddFoundAgent(foundID string, consent int) (err error) {
	ctx, end, err := a.beginAgents("adding an assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	found, program, err := a.offeredProgram(foundID, consent)
	if err != nil {
		return err
	}
	if found.Agent == "" {
		return errNotFound
	}
	if found.TooOld {
		return errTooOld
	}
	return a.addOwn(ctx, storage.Agent{ID: found.Agent, Source: storage.AgentFound}, program, consent)
}

// ChooseCustomAgent asks for the program of another assistant in a file dialog.
// It returns nothing when the person closes it.
func (a *App) ChooseCustomAgent() (chosen *FoundAgent, err error) {
	_, end, err := a.beginAgents("choosing an assistant's program")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	pick := a.agents.pick
	if pick == nil {
		pick = func() (string, error) {
			return wailsRuntime.OpenFileDialog(a.appContext(), wailsRuntime.OpenDialogOptions{
				Title: "Choose the assistant's program", ResolvesAliases: true,
				TreatPackagesAsDirectories: true, ShowHiddenFiles: runtime.GOOS != "windows",
			})
		}
	}
	file, err := pick()
	if err != nil {
		return nil, fmt.Errorf("failed to open the file dialog: %w", err)
	}
	if file == "" {
		return nil, nil
	}
	program, err := find.Check(file)
	switch {
	case errors.Is(err, find.ErrUnsafe):
		return nil, errProgramUnsafe
	case err != nil:
		return nil, errNotAProgram
	}
	name := strings.TrimSuffix(filepath.Base(program.Path), filepath.Ext(program.Path))
	found := a.offer(FoundAgent{Name: name, Path: program.Path}, program)
	return &found, nil
}

// AddCustomAgent adds the program that ChooseCustomAgent returned, to be started
// with args, after the person agreed to what it sees.
func (a *App) AddCustomAgent(foundID string, args []string, consent int) (err error) {
	ctx, end, err := a.beginAgents("adding an assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	found, program, err := a.offeredProgram(foundID, consent)
	if err != nil {
		return err
	}
	if found.Agent != "" {
		return errNotFound
	}
	if len(args) > maxArguments || slices.ContainsFunc(args, func(arg string) bool {
		return len(arg) > maxArgument || strings.ContainsRune(arg, 0)
	}) {
		return errTooManyArguments
	}
	stored, err := a.store.Agents()
	if err != nil {
		return err
	}
	number := 1
	for slices.ContainsFunc(stored, func(s storage.Agent) bool { return s.ID == customPrefix+strconv.Itoa(number) }) {
		number++
	}
	return a.addOwn(ctx, storage.Agent{
		ID: customPrefix + strconv.Itoa(number), Source: storage.AgentCustom, Args: args,
	}, program, consent)
}

// offeredProgram returns what was offered under an id, checked again.
func (a *App) offeredProgram(foundID string, consent int) (FoundAgent, find.Program, error) {
	if consent != agent.ConsentVersion {
		return FoundAgent{}, find.Program{}, errSheetChanged
	}
	a.agents.mu.Lock()
	offered, ok := a.agents.found[foundID]
	a.agents.mu.Unlock()
	if !ok {
		return FoundAgent{}, find.Program{}, errNotFound
	}
	program, err := find.Check(offered.program.Path)
	switch {
	case errors.Is(err, find.ErrUnsafe):
		return FoundAgent{}, find.Program{}, errProgramUnsafe
	case err != nil || program.Path != offered.program.Path:
		return FoundAgent{}, find.Program{}, errNotFound
	}
	return offered.FoundAgent, program, nil
}

// addOwn stores an assistant the person installed themselves, with their yes. It
// takes the place of one of the same id, whose conversation ends.
func (a *App) addOwn(ctx context.Context, added storage.Agent, program find.Program, consent int) error {
	if !a.agents.changing.CompareAndSwap(false, true) {
		return errSetupBusy
	}
	defer a.agents.changing.Store(false)
	if err := a.endConversationWith(ctx, added.ID); err != nil {
		return err
	}
	added.Path, added.ProgramSize, added.ProgramModified = program.Path, program.Size, program.Modified
	added.ConsentVersion = consent
	return a.store.SaveAgent(added)
}
