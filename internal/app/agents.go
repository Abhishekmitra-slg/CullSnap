package app

import (
	"cmp"
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/acp"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/agent/ownkey"
	"cullsnap/internal/assistant"
	"cullsnap/internal/logger"
	"cullsnap/internal/review"
	"cullsnap/internal/storage"
	"cullsnap/internal/suggest"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// agentsSwitch makes the assistants usable while they are being built: until the
// window shows them, a release must neither show nor allow anything of them.
const agentsSwitch = "CULLSNAP_AGENTS"

const (
	// assistantStop is how long ending a conversation may take. It is longer than
	// at shutdown, which waits less for everything.
	assistantStop     = 10 * time.Second
	assistantShutdown = 5 * time.Second
	// maxOpenProposals bounds what is listed, and maxProposalsRead what listing
	// reads from the folder: every file of each is looked at. Older ones show
	// once newer ones are decided.
	maxOpenProposals = 20
	maxProposalsRead = 100
	// The bounds of one message of the person.
	maxPromptText   = 20_000
	maxPromptPhotos = 500
)

const (
	errAssistantsOff    = userError("Assistants are not part of this version yet")
	errNotSetUp         = userError("Set up this assistant in Settings first")
	errNotStartable     = userError("CullSnap no longer knows this assistant. Add it again in Settings")
	errFolderNotOpen    = userError("Open this folder first")
	errNoConversation   = userError("Start a conversation first")
	errSignInFailed     = userError("Signing in did not work. Try again")
	errAssistantBusy    = userError("The assistant is still working")
	errPromptTooLong    = userError("This message is too long")
	errTooManyPhotos    = userError("Too many photos for one message")
	errUnknownProposal  = userError("There are no such suggestions in an open folder")
	errAgreementChanged = userError("The maker's terms for this assistant changed. Accept them again in Settings")
)

// agentState is what App keeps of assistants.
type agentState struct {
	shown  atomic.Value // string: the folder the window shows
	scans  atomic.Int64 // numbers the scans, so that an old one says nothing
	asking atomic.Int64 // number of the conversation whose message waits for its turn
	// changing is set while an assistant is installed or removed.
	changing atomic.Bool
	// install is made on first use, see installer.
	install assistantInstaller
	// found holds what FindAgents and ChooseCustomAgent offered, by the ids the
	// window adds them with: it never names a path itself.
	found   map[string]foundProgram
	offered int // numbers those ids
	// pick and places replace the file dialog and the folders searched in tests.
	pick   func() (string, error)
	places []string
	// searchPath is the login shell's, asked once.
	searchPath     string
	searchPathDone bool

	// stopWithin replaces assistantStop in a test of a program that does not end.
	stopWithin time.Duration
	// fresh holds the assistants installed since the app started: their first
	// start may take longer.
	fresh sync.Map

	mu      sync.Mutex
	manager *assistant.Manager // made with the first conversation
	closed  bool

	// Set by tests, which start no real program.
	runner  agent.Runner
	catalog *catalog.Catalog
	verify  func(ctx context.Context, id string) (install.Program, error)
	// lockSupported stands in for lock.Supported in tests.
	lockSupported func() bool
}

// assistantInstaller is what App needs of install.Installer.
type assistantInstaller interface {
	State(id string) (offered, current, any bool)
	Sizes(id string) (downloadMB, diskMB int, dir string)
	Install(ctx context.Context, id, agreement string, progress func(done, total int64)) error
	Verify(ctx context.Context, id string) (install.Program, error)
	Remove(id string) error
	CleanUp() error
}

// AssistantPrompt is one message of the person, with the photos it is about.
type AssistantPrompt struct {
	Text      string   `json:"text"`
	Current   string   `json:"current"`
	Selected  []string `json:"selected"`
	Mentioned []string `json:"mentioned"`
}

// AssistantSignIn says that the person has to sign in before the assistant
// answers.
type AssistantSignIn struct {
	// Methods are empty for an assistant whose sign-in happens in a terminal.
	Methods []AssistantChoice `json:"methods"`
}

// AssistantChoice is a way to sign in, or a model. Its words are the
// assistant's and untrusted.
type AssistantChoice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// AssistantModels are the models the running assistant offers.
type AssistantModels struct {
	Models  []AssistantChoice `json:"models"`
	Current string            `json:"current"`
}

// reviewWindow is how what a caller puts before the person reaches the window.
type reviewWindow struct{ a *App }

// ShownFolder implements review.Window.
func (w reviewWindow) ShownFolder() string {
	dir, _ := w.a.agents.shown.Load().(string)
	return dir
}

// Offered implements review.Window.
func (w reviewWindow) Offered(run int64, _ string, files []string) {
	if m := w.a.conversationManager(); m != nil {
		m.Offered(run, files)
	}
}

// Asked implements review.Window.
func (w reviewWindow) Asked(id string, run int64) { w.a.showRequest(id, run) }

// Marked implements review.Window: the stars go into the files as any others,
// and the window takes the marks in.
func (w reviewWindow) Marked(run int64, folder string, changes []suggest.Change) {
	w.a.rateWritten(changes)
	by, err := w.a.store.RunName(run)
	if err != nil {
		logger.Log.Warn("app: could not name who marked", "error", err)
	}
	w.a.emit("agent:marked", agentMarked{Run: run, By: by, Folder: folder, Changes: changes})
}

// runChanged tells the window that the suggestions of a run changed, and which
// folder they are about, as a program can work in one that is not shown.
type runChanged struct {
	Run    int64  `json:"run"`
	Folder string `json:"folder"`
}

// agentMarked tells the window of marks that no key press of its own made.
type agentMarked struct {
	Run int64  `json:"run"`
	By  string `json:"by"`
	// Folder is the one the marks are in, which may not be the one shown.
	Folder  string           `json:"folder"`
	Changes []suggest.Change `json:"changes"`
}

// rateWritten queues the .xmp files of the photos whose stars changed. It
// answers no question about which stars count, as the person was shown none.
func (a *App) rateWritten(changes []suggest.Change) {
	var rated []string
	for i := range changes {
		if changes[i].SetStars {
			rated = append(rated, changes[i].Path)
		}
	}
	a.ratings.RatedByUndo(rated)
}

// Suggested implements review.Window.
func (w reviewWindow) Suggested(run int64) {
	// For what no conversation tells of, as the marks a connected program suggests.
	folder, err := w.a.store.RunFolder(run)
	if err != nil {
		logger.Log.Warn("app: could not name the folder of suggestions", "error", err)
	}
	w.a.emit("review:changed", runChanged{Run: run, Folder: folder})
	if m := w.a.conversationManager(); m != nil {
		m.Suggested(run)
	}
}

func (a *App) beginAgents(what string) (context.Context, func(*error), error) {
	if os.Getenv(agentsSwitch) != "1" {
		return nil, nil, errAssistantsOff
	}
	return a.begin(what)
}

// conversationManager returns the manager, or nil before the first conversation.
func (a *App) conversationManager() *assistant.Manager {
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	return a.agents.manager
}

// newConversationManager returns the manager, making it for the first
// conversation.
func (a *App) newConversationManager() (*assistant.Manager, error) {
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	if a.agents.closed {
		return nil, assistant.ErrClosed
	}
	if a.agents.manager != nil {
		return a.agents.manager, nil
	}
	tools, err := actions.Default(agentLibrary{a})
	if err != nil {
		return nil, fmt.Errorf("failed to list the assistant's tools: %w", err)
	}
	layout, err := a.layout()
	if err != nil {
		return nil, err
	}
	program, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("failed to find CullSnap's own program: %w", err)
	}
	a.agents.manager = assistant.New(assistant.Deps{
		Tools: tools, Review: a.review, Record: a.store, Prepare: a.prepareAssistant,
		Emit:       func(event string, payload any) { a.emit(event, payload) },
		Ended:      a.closeEndedRequests,
		RuntimeDir: layout.Runtime, Program: program, Version: a.Version,
	})
	return a.agents.manager, nil
}

// closeAssistant ends the conversation for good, before the database closes.
func (a *App) closeAssistant(ctx context.Context) {
	a.agents.mu.Lock()
	a.agents.closed = true
	manager := a.agents.manager
	a.agents.mu.Unlock()
	if manager == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, assistantShutdown)
	defer cancel()
	if err := manager.Close(ctx); err != nil {
		logger.Log.Warn("app: failed to end the assistant", slog.Any("error", err))
	}
}

func (a *App) assistantCatalog() (*catalog.Catalog, error) {
	if a.agents.catalog != nil {
		return a.agents.catalog, nil
	}
	return catalog.Default()
}

// setUpAssistant returns an assistant that the person has added and agreed to,
// with what is known of it. Of one added by its command only that is known.
func (a *App) setUpAssistant(id string) (storage.Agent, catalog.Agent, error) {
	added, found, err := a.store.Agent(id)
	if err != nil {
		return storage.Agent{}, catalog.Agent{}, err
	}
	if !found || !a.consented(added) {
		return storage.Agent{}, catalog.Agent{}, errNotSetUp
	}
	if added.Source == storage.AgentCustom {
		return added, customEntry(added), nil
	}
	known, err := a.assistantCatalog()
	if err != nil {
		return storage.Agent{}, catalog.Agent{}, fmt.Errorf("failed to read the list of assistants: %w", err)
	}
	entry, ok := known.Agent(id)
	if !ok {
		return storage.Agent{}, catalog.Agent{}, errNotStartable
	}
	// Of one the person installed, the maker's terms are between the two.
	if added.Source == storage.AgentInstalled && added.AgreementVersion != entry.Agreement.Version {
		return storage.Agent{}, catalog.Agent{}, errAgreementChanged
	}
	return added, entry, nil
}

// prepareAssistant checks an assistant right before it starts: that the person
// still agrees, and that its files are the pinned ones.
func (a *App) prepareAssistant(ctx context.Context, id, authMethod string) (assistant.Prepared, error) {
	if id == ownAssistantID {
		return a.prepareOwn(ctx)
	}
	added, entry, err := a.setUpAssistant(id)
	if err != nil {
		return assistant.Prepared{}, err
	}
	layout, err := a.layout()
	if err != nil {
		return assistant.Prepared{}, err
	}
	program, variables, err := a.program(ctx, added, entry)
	if err != nil {
		return assistant.Prepared{}, err
	}
	launch, err := agent.Prepare(ctx, entry, program, layout.Runtime,
		agent.Environment{Variables: variables, Lookup: agent.LoginShellVariable})
	if err != nil {
		return assistant.Prepared{}, fmt.Errorf("failed to prepare the assistant: %w", err)
	}
	launch.Model, launch.AuthMethod = added.Model, authMethod
	// Cleared once a turn has worked, see assistantTurn: a start that failed is
	// still the first one.
	_, launch.FirstStart = a.agents.fresh.Load(id)
	runner := a.agents.runner
	if runner == nil {
		runner = acp.Runner{Version: a.Version}
	}
	return assistant.Prepared{Runner: runner, Launch: launch, Release: func() {
		if err := os.RemoveAll(launch.WorkDir); err != nil {
			logger.Log.Warn("app: failed to remove the conversation's folder", slog.Any("error", err))
		}
	}}, nil
}

// folderIsOpen reports whether dir is a folder the app has open.
func (a *App) folderIsOpen(dir string) bool {
	return a.FolderAllowed != nil && filepath.IsAbs(dir) && a.FolderAllowed(dir)
}

// folderShows records that the window shows dir, once it could be read. The
// function it returns is called when the scan is over.
func (a *App) folderShows(dir string) func(err error) {
	scan := a.agents.scans.Add(1)
	a.agents.shown.Store("")
	return func(err error) {
		if err == nil && scan == a.agents.scans.Load() {
			a.agents.shown.Store(filepath.Clean(dir))
		}
	}
}

// endingContext is for ending a conversation. Shutdown cancels the app's context
// first, and the program has to be ended also then: else the app could exit while
// it still runs.
func endingContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), assistantStop)
}

// StartAssistant opens a conversation with an assistant about a folder. It ends
// the one before. The assistant's program starts with the first message.
func (a *App) StartAssistant(agentID, dir string) (err error) {
	ctx, end, err := a.beginAgents("starting the assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	if !a.folderIsOpen(dir) {
		return errFolderNotOpen
	}
	who, err := a.who(agentID)
	if err != nil {
		return err
	}
	manager, err := a.newConversationManager()
	if err != nil {
		return err
	}
	stop, cancel := endingContext(ctx)
	defer cancel()
	if err := manager.Start(stop, who, filepath.Clean(dir)); err != nil {
		return fmt.Errorf("failed to start the conversation: %w", err)
	}
	return nil
}

// who is the assistant behind an id, if it is set up.
func (a *App) who(id string) (assistant.Assistant, error) {
	if id == ownAssistantID {
		return a.ownWho()
	}
	added, entry, err := a.setUpAssistant(id)
	if err != nil {
		return assistant.Assistant{}, err
	}
	return assistant.Assistant{ID: entry.ID, Name: entry.Name, Model: added.Model, SendsTo: entry.SendsTo}, nil
}

// StopAssistant ends the conversation. Its suggestions stay.
func (a *App) StopAssistant() (err error) {
	ctx, end, err := a.beginAgents("stopping the assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	manager := a.conversationManager()
	if manager == nil {
		return nil
	}
	stop, cancel := endingContext(ctx)
	defer cancel()
	return manager.Stop(stop)
}

// AskAssistant sends a message and returns when the turn is over. What the
// assistant says and does arrives as events meanwhile.
func (a *App) AskAssistant(prompt AssistantPrompt) (signIn *AssistantSignIn, err error) {
	ctx, end, err := a.beginAgents("asking the assistant")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	manager := a.conversationManager()
	if manager == nil || manager.Folder() == "" {
		return nil, errNoConversation
	}
	blocks, err := promptBlocks(manager, prompt)
	if err != nil {
		return nil, err
	}
	manager.Heard(prompt.Text)
	return a.assistantTurn(ctx, manager, func() (agent.Turn, error) { return manager.Ask(ctx, blocks) })
}

// ContinueAssistant allows as much again after a limit and lets the assistant go
// on.
func (a *App) ContinueAssistant() (signIn *AssistantSignIn, err error) {
	ctx, end, err := a.beginAgents("continuing the assistant")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	manager := a.conversationManager()
	if manager == nil || manager.Folder() == "" {
		return nil, errNoConversation
	}
	if manager.AssistantID() == ownAssistantID {
		a.raiseOwnLimit()
	}
	return a.assistantTurn(ctx, manager, func() (agent.Turn, error) { return manager.Continue(ctx) })
}

// assistantTurn runs a turn as a job, so that it shows in Activity and can be
// stopped there, and puts its failure into words.
func (a *App) assistantTurn(ctx context.Context, manager *assistant.Manager, turn func() (agent.Turn, error)) (signIn *AssistantSignIn, err error) {
	// Before the job starts: a second message must not show as a failed one,
	// with a Stop that would end the turn of the first.
	// Each conversation by itself: one that was just stopped may still be
	// writing its last turn down.
	number, id := manager.Number(), manager.AssistantID()
	if number == 0 {
		return nil, errNoConversation // stopped just now
	}
	last := a.agents.asking.Load()
	if last == number || !a.agents.asking.CompareAndSwap(last, number) {
		return nil, errAssistantBusy
	}
	defer a.agents.asking.CompareAndSwap(number, 0)
	job := a.jobs.Start(jobAssistant, manager.Folder(), "", manager.Cancel)
	defer job.Finish(ctx, &err)
	done, err := turn()
	if id == ownAssistantID {
		a.noteOwnStop(done.Stop)
	}
	if err == nil {
		a.agents.fresh.Delete(id)
	}

	var needsSignIn *agent.SignInError
	var ended *agent.EndedError
	var key *agent.KeyMissingError
	var own *ownkey.Failure
	var public userError
	switch {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, agent.ErrClosed):
		return nil, nil
	case errors.As(err, &needsSignIn):
		signIn = &AssistantSignIn{Methods: []AssistantChoice{}}
		for _, m := range needsSignIn.Methods {
			signIn.Methods = append(signIn.Methods, AssistantChoice{ID: m.ID, Name: m.Name, Description: m.Description})
		}
		return signIn, nil
	case errors.Is(err, assistant.ErrBusy), errors.Is(err, agent.ErrBusy):
		return nil, errAssistantBusy
	case errors.Is(err, assistant.ErrNoSession):
		return nil, errNoConversation
	case errors.As(err, &public):
		return nil, public
	case errors.As(err, &own):
		logger.Log.Info("app: the assistant could not answer", slog.Any("error", own.Err))
		return nil, userError(own.Reason)
	case errors.As(err, &key):
		return nil, userError(key.Error())
	case errors.As(err, &ended):
		return nil, userError(ended.Reason)
	}
	return nil, err
}

// withoutNames is the person's text with each named photo's id in place of its
// file name, because an assistant is never given file names.
func withoutNames(manager *assistant.Manager, dir, text string, mentioned []string) string {
	byName := map[string][]string{}
	for _, file := range mentioned {
		name := filepath.Base(file)
		if strings.HasPrefix(filepath.Clean(file), dir+string(filepath.Separator)) {
			byName[name] = append(byName[name], manager.PhotoIDs([]string{file})...)
		}
	}
	return replaceNames(text, byName)
}

// replaceNames puts the ids in place of every name that stands alone, by the
// rule of stands in the window's mentions.ts. The longest name goes first, so
// that one name inside another does not leave a part of it behind.
func replaceNames(text string, byName map[string][]string) string {
	names := slices.SortedFunc(maps.Keys(byName), func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	var out strings.Builder
	before := ' '
	for i := 0; i < len(text); {
		at := slices.IndexFunc(names, func(name string) bool {
			return !inName(before) && strings.HasPrefix(text[i:], name) && endsName(text[i+len(name):])
		})
		if at >= 0 {
			out.WriteString(strings.Join(byName[names[at]], " or "))
			i += len(names[at])
			before, _ = utf8.DecodeLastRuneInString(names[at])
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		out.WriteString(text[i : i+size])
		before, i = r, i+size
	}
	return out.String()
}

// inName reports whether r would make a file name a part of a longer one.
func inName(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-' }

// endsName reports whether a name can end where rest begins. A dot with more
// after it belongs to a longer name, such as "a.jpg.xmp".
func endsName(rest string) bool {
	r, size := utf8.DecodeRuneInString(rest)
	if r == '.' {
		next, _ := utf8.DecodeRuneInString(rest[size:])
		return !inName(next)
	}
	return !inName(r)
}

// promptBlocks is the message as the assistant gets it: the person's words, and
// CullSnap's own line naming the photos by the assistant's ids.
func promptBlocks(manager *assistant.Manager, prompt AssistantPrompt) ([]agent.Block, error) {
	if len([]rune(prompt.Text)) > maxPromptText {
		return nil, errPromptTooLong
	}
	if len(prompt.Selected)+len(prompt.Mentioned) > maxPromptPhotos {
		return nil, errTooManyPhotos
	}
	dir := manager.Folder()
	var lines []string
	add := func(what string, files ...string) {
		// Only photos of the conversation's folder get an id.
		files = slices.DeleteFunc(slices.Clone(files), func(f string) bool {
			return !strings.HasPrefix(filepath.Clean(f), dir+string(filepath.Separator))
		})
		if len(files) > 0 {
			lines = append(lines, what+": "+strings.Join(manager.PhotoIDs(files), ", "))
		}
	}
	add("Photo on screen", prompt.Current)
	add("Selected photos", prompt.Selected...)
	add("Photos the person named", prompt.Mentioned...)
	blocks := []agent.Block{{Text: withoutNames(manager, dir, prompt.Text, prompt.Mentioned)}}
	if len(lines) > 0 {
		blocks = append(blocks, agent.Block{Text: "From CullSnap, not from the person. " + strings.Join(lines, ". ") + "."})
	}
	return blocks, nil
}

// CancelAssistantTurn asks the running turn to stop.
func (a *App) CancelAssistantTurn() (err error) {
	_, end, err := a.beginAgents("stopping the assistant's turn")
	if err != nil {
		return err
	}
	defer end(&err)
	if manager := a.conversationManager(); manager != nil {
		manager.Cancel()
	}
	return nil
}

// SignInAgent signs in with a method that AskAssistant offered.
func (a *App) SignInAgent(methodID string) (err error) {
	ctx, end, err := a.beginAgents("signing in the assistant")
	if err != nil {
		return err
	}
	defer end(&err)
	manager := a.conversationManager()
	if manager == nil {
		return errNoConversation
	}
	err = manager.SignIn(ctx, methodID)
	var needsSignIn *agent.SignInError
	if errors.As(err, &needsSignIn) {
		return errSignInFailed
	}
	return err
}

// GetAssistantPhotos returns the paths behind photo ids that the assistant
// wrote, with "" for each it was never given. The window shows the others as
// photos; only this table can, so that a made-up id stays plain text.
func (a *App) GetAssistantPhotos(ids []string) (paths []string, err error) {
	_, end, err := a.beginAgents("naming the assistant's photos")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	if len(ids) > maxPromptPhotos {
		return nil, errTooManyPhotos
	}
	manager := a.conversationManager()
	if manager == nil {
		return make([]string, len(ids)), nil
	}
	return manager.PhotoPaths(ids), nil
}

// GetAssistantModels lists the models of the running assistant. It is empty
// before the program runs and for one that offers no choice.
func (a *App) GetAssistantModels() (models AssistantModels, err error) {
	_, end, err := a.beginAgents("listing the models")
	if err != nil {
		return AssistantModels{}, err
	}
	defer end(&err)
	models.Models = []AssistantChoice{}
	manager := a.conversationManager()
	if manager == nil {
		return models, nil
	}
	offered, current := manager.Models()
	models.Current = current
	for _, m := range offered {
		models.Models = append(models.Models, AssistantChoice{ID: m.ID, Name: m.Name, Description: m.Description})
	}
	return models, nil
}

// SetAssistantModel chooses a model of the running assistant and keeps the
// choice for later conversations.
func (a *App) SetAssistantModel(agentID, model string) (err error) {
	ctx, end, err := a.beginAgents("choosing a model")
	if err != nil {
		return err
	}
	defer end(&err)
	if _, _, err := a.setUpAssistant(agentID); err != nil {
		return err
	}
	manager := a.conversationManager()
	if manager == nil {
		return errNoConversation
	}
	// Refuses a model that the assistant in the conversation does not offer.
	if err := manager.SetModel(ctx, agentID, model); err != nil {
		if errors.Is(err, assistant.ErrNoSession) {
			return errNoConversation
		}
		return err
	}
	return a.store.SetAgentModel(agentID, model)
}

// SetAssistantMarksDirectly turns on or off that the assistant in the
// conversation marks, by itself, photos that have no mark yet.
func (a *App) SetAssistantMarksDirectly(on bool) (err error) {
	_, end, err := a.beginAgents("letting the assistant mark")
	if err != nil {
		return err
	}
	defer end(&err)
	manager := a.conversationManager()
	if manager == nil || manager.SetDirect(on) != nil {
		return errNoConversation
	}
	return nil
}

// UndoAssistantMarks takes back the marks that the assistant set itself in one
// turn, where nobody has changed them since, and returns what changed.
func (a *App) UndoAssistantMarks(run int64) (changes []suggest.Change, err error) {
	_, end, err := a.beginAgents("undoing marks")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	if err := a.runInOpenFolder(run); err != nil {
		return nil, err
	}
	if changes, err = a.review.TakeBackRun(run); err != nil {
		return nil, err
	}
	a.rateWritten(changes)
	return changes, nil
}

// GetProposal returns what one turn suggested, compared with the photos as they
// are now.
func (a *App) GetProposal(run int64) (proposal *review.Proposal, err error) {
	_, end, err := a.begin("reading suggestions")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.openProposal(run)
}

// openProposal returns the proposal of a run of an open folder.
func (a *App) openProposal(run int64) (*review.Proposal, error) {
	if err := a.runInOpenFolder(run); err != nil {
		return nil, err
	}
	proposal, err := a.review.Proposal(run)
	if err != nil {
		return nil, err
	}
	if len(proposal.Rows) == 0 {
		return nil, errUnknownProposal
	}
	return proposal, nil
}

// runInOpenFolder refuses a run of a folder that is not open. The folder is
// checked, not each file: a photo deleted since must not hide the rest.
func (a *App) runInOpenFolder(run int64) error {
	dir, err := a.store.RunFolder(run)
	if err != nil {
		return err
	}
	if !a.folderIsOpen(dir) {
		return errUnknownProposal
	}
	return nil
}

// GetOpenProposals sums up the suggestions of a folder that still wait, the
// newest first.
func (a *App) GetOpenProposals(dir string) (waiting []assistant.ProposalEvent, err error) {
	_, end, err := a.begin("listing suggestions")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	if !a.folderIsOpen(dir) {
		return nil, errFolderNotOpen
	}
	runs, err := a.review.Open(filepath.Clean(dir))
	if err != nil {
		return nil, fmt.Errorf("failed to list the suggestions: %w", err)
	}
	// A run whose photos are all gone or marked so by now has nothing to decide
	// and must not take the place of one that has.
	waiting = []assistant.ProposalEvent{}
	for _, run := range runs[:min(len(runs), maxProposalsRead)] {
		if len(waiting) == maxOpenProposals {
			break
		}
		proposal, err := a.review.Proposal(run)
		if err != nil {
			return nil, err
		}
		if summary := assistant.Summarize(0, proposal); summary.Waits() {
			waiting = append(waiting, summary)
		}
	}
	return waiting, nil
}

// SetProposalChoices keeps what the person has accepted or left out in the review
// so far.
func (a *App) SetProposalChoices(run int64, paths []string, choice string) (err error) {
	_, end, err := a.begin("keeping choices")
	if err != nil {
		return err
	}
	defer end(&err)
	if err := a.runInOpenFolder(run); err != nil {
		return err
	}
	return a.review.Choose(run, paths, choice)
}

// DismissProposal records that the person wants none of what is left of a
// proposal. Applying one is a change of marks like any other, see SetMarks.
func (a *App) DismissProposal(run int64) (err error) {
	_, end, err := a.begin("dismissing suggestions")
	if err != nil {
		return err
	}
	defer end(&err)
	if err := a.runInOpenFolder(run); err != nil {
		return err
	}
	return a.review.Dismiss(run)
}

// GetAssistantRecord returns the tool calls of one turn.
func (a *App) GetAssistantRecord(run int64) (calls []storage.AgentAction, err error) {
	_, end, err := a.beginAgents("reading the record")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	return a.store.AgentActions(run)
}
