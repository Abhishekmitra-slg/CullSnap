package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/connect"
	"cullsnap/internal/connect/install"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/connection"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// What Settings calls for the person's own programs. None of it is an action:
// no assistant and no connected program can let another in or widen what it may.

const (
	errProgramsOff       = userError("Connecting your own programs is not available in this version")
	errProgramsElsewhere = userError("Another CullSnap window has your connected programs. Change them there")
	errNoSuchProgram     = userError("This program is no longer connected")
	errWholeDisk         = userError("Pick a folder, not a whole disk")
	errNotOffered        = userError("This can't be set for this kind of step")
	errOtherCommand      = userError("There is already another program called cullsnap there, and CullSnap does not replace it")
)

// The choices of a row of permissions.
const (
	permissionOff   = "off"
	permissionAsk   = "ask"
	permissionAllow = "allow"
)

// The kinds of a ProgramEntry.
const (
	entryCommand  = "command"
	entrySettings = "settings"
	entryScript   = "script"
)

// Which folders a connection may work on, as Settings shows it.
const (
	foldersShown  = "shown"
	foldersOpened = "opened"
	foldersPicked = "picked"
)

// ConnectedProgram is one program of the person's own, as Settings shows it.
type ConnectedProgram struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Program string `json:"program"`
	Paused  bool   `json:"paused"`
	// LastUsed is empty until the program has done something.
	LastUsed string           `json:"lastUsed"`
	Folders  string           `json:"folders"` // shown, opened or picked
	Picked   []string         `json:"picked"`
	Rows     []ProgramAllowed `json:"rows"`
}

// ProgramAllowed is one group of steps and what a program may do with it.
type ProgramAllowed struct {
	Group string `json:"group"`
	Value string `json:"value"` // off, ask or allow
	// Choices are the values that can be set.
	Choices []string `json:"choices"`
}

// ConnectedPrograms is everything Settings shows about them.
type ConnectedPrograms struct {
	// Elsewhere says that another CullSnap has them, so nothing can be changed here.
	Elsewhere bool               `json:"elsewhere"`
	Programs  []ConnectedProgram `json:"programs"`
}

// ProgramConsent is what the person reads before a program is let in.
type ProgramConsent struct {
	Version int `json:"version"`
	// Sees lists what it sees of the folder that CullSnap shows.
	Sees  []string `json:"sees"`
	Notes []string `json:"notes"`
}

// ProgramEntry is what a program needs to find CullSnap. It holds no secret.
type ProgramEntry struct {
	// Kind says what Text is: a "command" to run once, the "settings" to add to
	// the program's file, or an example for a "script".
	Kind string `json:"kind"`
	// Text is empty for a script while the `cullsnap` command is not installed.
	Text string `json:"text"`
}

// CommandInstall is the state of the `cullsnap` command.
type CommandInstall struct {
	State     string `json:"state"` // missing, installed, needsRepair or foreign
	Path      string `json:"path"`
	Removable bool   `json:"removable"`
	OnPath    bool   `json:"onPath"`
}

func (a *App) programManager() (*connect.Manager, error) {
	a.programs.mu.Lock()
	defer a.programs.mu.Unlock()
	if a.programs.manager == nil {
		return nil, errProgramsOff
	}
	return a.programs.manager, nil
}

func programError(doing string, err error) error {
	switch {
	case errors.Is(err, connect.ErrElsewhere):
		return errProgramsElsewhere
	case errors.Is(err, connect.ErrNoConnection):
		return errNoSuchProgram
	}
	logger.Log.Warn("app: failed to "+doing, slog.Any("error", err))
	return fmt.Errorf("failed to %s: %w", doing, err)
}

// GetConnections lists the connected programs. It fails while connecting is
// switched off, and the window then shows nothing of it.
func (a *App) GetConnections() (ConnectedPrograms, error) {
	var none ConnectedPrograms
	manager, err := a.programManager()
	if err != nil {
		return none, err
	}
	all := ConnectedPrograms{Elsewhere: manager.ElsewhereOpen(), Programs: []ConnectedProgram{}}
	connections := manager.List()
	for i := range connections {
		shown, err := a.connectedProgram(&connections[i])
		if err != nil {
			return none, programError("read the connected programs", err)
		}
		all.Programs = append(all.Programs, shown)
	}
	return all, nil
}

func (a *App) connectedProgram(c *connection.Connection) (ConnectedProgram, error) {
	shown := ConnectedProgram{
		ID: c.ID, Name: c.Name, Program: c.Program, Paused: !c.Enabled,
		Folders: c.Folders, Picked: []string{},
	}
	if !c.LastUsed.IsZero() {
		shown.LastUsed = c.LastUsed.UTC().Format(time.RFC3339)
	}
	if c.Folders != connection.FolderShown && c.Folders != connection.FoldersOpened {
		shown.Folders = foldersPicked
		shown.Picked = pickedFolders(c.Folders)
	}
	rules, err := a.store.PermissionRules(permission.Connection, c.ID)
	if err != nil {
		return shown, fmt.Errorf("failed to read the permissions: %w", err)
	}
	policy := permission.Policy{Origin: permission.Connection, CallerID: c.ID, Rules: rules}
	for _, group := range permission.Groups() {
		limits, ok := permission.Limits(group, permission.Connection)
		if !ok {
			continue
		}
		value, _ := permission.Effective(permission.Operation{Group: group, Range: limits}, policy)
		shown.Rows = append(shown.Rows, ProgramAllowed{
			Group: string(group), Value: permissionName(value), Choices: choices(group),
		})
	}
	return shown, nil
}

func pickedFolders(stored string) []string {
	folders := []string{}
	if err := json.Unmarshal([]byte(stored), &folders); err != nil {
		return []string{}
	}
	return folders
}

func permissionName(value permission.Value) string {
	if value == permission.Deny {
		return permissionOff
	}
	return string(value)
}

// choices are what the person can set for a group. A step that only reads is on
// or off, and every other one is off or asks. None is offered without asking: a
// connection never has the setting that lets review.Desk mark at once, and
// nothing counts the files that it moves or exports, so that limit could not be
// kept.
func choices(group permission.Group) []string {
	switch group {
	case permission.Lists, permission.Photos, permission.Faces, permission.Analysis:
		return []string{permissionOff, permissionAllow}
	}
	return []string{permissionOff, permissionAsk}
}

// SetConnectionPermission changes one row of one program. The next call goes by it.
func (a *App) SetConnectionPermission(id, group, value string) (err error) {
	_, end, err := a.begin("changing what a program may do")
	if err != nil {
		return err
	}
	defer end(&err)
	manager, err := a.programManager()
	if err != nil {
		return err
	}
	if manager.ElsewhereOpen() {
		return errProgramsElsewhere
	}
	if _, ok := manager.Connection(id); !ok {
		return errNoSuchProgram
	}
	if _, ok := permission.Limits(permission.Group(group), permission.Connection); !ok || !slices.Contains(choices(permission.Group(group)), value) {
		return errNotOffered
	}
	stored := permission.Value(value)
	if value == permissionOff {
		stored = permission.Deny
	}
	err = a.store.SetPermissionRule(&permission.Rule{
		Origin: permission.Connection, CallerID: id, Group: permission.Group(group), Value: stored,
	})
	if err != nil {
		return programError("store the permission", err)
	}
	if stored == permission.Deny {
		// What was asked under the permission does not outlive it.
		a.review.Requests().CloseKinds(id, func(kind string) bool { return actions.AskUnder(kind, permission.Group(group)) })
		a.emit(requestsChanged)
	}
	logger.Log.Info("app: a permission of a connected program changed",
		slog.String("connection", id), slog.String("group", group), slog.String("value", value))
	return nil
}

// programSees words what a program gets, for each line that a tool's answer is
// tagged with. A test fails for a line that a tool has and this lacks.
var programSees = map[string]string{
	actions.SeesPictures:     "Small copies of the photos",
	actions.SeesFaces:        "Close-ups of faces at full detail",
	actions.SeesPeople:       "Which photos show the same person, without names",
	actions.SeesNames:        "File names and file paths",
	actions.SeesExposure:     "For each photo the kind of file, its size, when it was taken and its exposure",
	actions.SeesMarks:        "Your picks, rejects and stars, and which photos you exported",
	actions.SeesAI:           "Scores and descriptions from AI analysis, groups of similar shots and the number of faces",
	actions.SeesInstructions: "Your instructions for judging photos",
}

// GetConnectionConsent returns the text the person agrees to. It covers the
// folder CullSnap shows, which is what a new connection starts with.
func (a *App) GetConnectionConsent() (ProgramConsent, error) {
	if _, err := a.programManager(); err != nil {
		return ProgramConsent{}, err
	}
	var sees []string
	for _, line := range actions.SetupLines() {
		if words, ok := programSees[line]; ok {
			sees = append(sees, words)
		}
	}
	return ProgramConsent{
		Version: connect.ConsentVersion,
		Sees:    sees,
		Notes: []string{
			"It can also see the dates and photo counts of your other recent folders, without their names.",
			"People in the photos can be recognised. If these are a client's photos, check that you may share them.",
			"This lets a program you run yourself use CullSnap. CullSnap can't see what else that program does or where it sends your photos.",
		},
	}, nil
}

// AddConnection lets a program in, once the person has agreed to the text.
func (a *App) AddConnection(name, program string, consent int) (added ConnectedProgram, err error) {
	var none ConnectedProgram
	_, end, err := a.begin("adding a program")
	if err != nil {
		return none, err
	}
	defer end(&err)
	manager, err := a.programManager()
	if err != nil {
		return none, err
	}
	c, err := manager.Create(name, program, consent)
	if err != nil {
		return none, programError("add the program", err)
	}
	return a.connectedProgram(&c)
}

// PauseConnection ends what a program is doing and refuses it until resumed.
func (a *App) PauseConnection(id string) error {
	return a.changeConnection("pause the program", func(m *connect.Manager) error {
		// The program is cut off even if that can't be stored, and a program that
		// is cut off is not to be answered, so its cards go either way.
		err := m.Pause(id)
		a.review.Requests().Close(id)
		a.emit(requestsChanged)
		return err
	})
}

// ResumeConnection lets a paused program in again.
func (a *App) ResumeConnection(id string) error {
	return a.changeConnection("resume the program", func(m *connect.Manager) error { return m.Resume(id) })
}

// RemoveConnection forgets a program, its secret and what it was allowed.
func (a *App) RemoveConnection(id string) error {
	return a.changeConnection("remove the program", func(m *connect.Manager) error {
		err := m.Remove(id)
		a.programs.mu.Lock()
		if a.programs.scopes != nil {
			a.programs.scopes.Forget(id)
		}
		a.programs.mu.Unlock()
		a.review.Requests().Close(id)
		a.emit(requestsChanged)
		return err
	})
}

func (a *App) changeConnection(doing string, change func(*connect.Manager) error) (err error) {
	_, end, err := a.begin(doing)
	if err != nil {
		return err
	}
	defer end(&err)
	manager, err := a.programManager()
	if err != nil {
		return err
	}
	if err := change(manager); err != nil {
		return programError(doing, err)
	}
	return nil
}

// SetConnectionFolders switches a program to the folder CullSnap shows, or to
// every folder the person has opened. A picked list comes only from
// ChooseConnectionFolder, so that no path of the window's word is granted.
func (a *App) SetConnectionFolders(id, which string) error {
	if which != foldersShown && which != foldersOpened {
		return errNotOffered
	}
	return a.changeConnection("change the folders", func(m *connect.Manager) error { return m.SetFolders(id, which) })
}

// ChooseConnectionFolder asks for a folder with the system's dialog and adds it
// to the program's list, which from then on is all it may work on.
func (a *App) ChooseConnectionFolder(id string) error {
	manager, err := a.programManager()
	if err != nil {
		return err
	}
	if _, ok := manager.Connection(id); !ok {
		return errNoSuchProgram
	}
	dir, err := a.pickFolder("Choose a folder this program may work on")
	if err != nil {
		return fmt.Errorf("failed to open the folder dialog: %w", err)
	}
	if dir == "" {
		return nil // cancelled
	}
	dir = filepath.Clean(dir)
	// A folder can be a link to a whole disk, as /Volumes/Macintosh HD is on a
	// Mac, and a program's paths are resolved the same way.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("failed to look at the chosen folder: %w", err)
	}
	if wholeDisk(dir) || wholeDisk(resolved) {
		return errWholeDisk
	}
	return a.changeFolders(id, func(folders []string) []string {
		if slices.Contains(folders, dir) {
			return folders
		}
		return append(folders, dir)
	})
}

// RemoveConnectionFolder takes one folder off a program's picked list. It can
// only narrow: without its last folder the program may work on none.
func (a *App) RemoveConnectionFolder(id, folder string) error {
	return a.changeFolders(id, func(folders []string) []string {
		return slices.DeleteFunc(folders, func(have string) bool { return have == folder })
	})
}

// changeFolders changes the picked list as it is stored now: a dialog may have
// stood open for long.
func (a *App) changeFolders(id string, change func([]string) []string) (err error) {
	_, end, err := a.begin("changing a program's folders")
	if err != nil {
		return err
	}
	defer end(&err)
	manager, err := a.programManager()
	if err != nil {
		return err
	}
	c, ok := manager.Connection(id)
	if !ok {
		return errNoSuchProgram
	}
	stored, err := json.Marshal(change(pickedFolders(c.Folders)))
	if err != nil {
		return fmt.Errorf("failed to write the folders: %w", err)
	}
	if err := manager.SetFolders(id, string(stored)); err != nil {
		return programError("change the folders", err)
	}
	return nil
}

func wholeDisk(dir string) bool {
	return !filepath.IsAbs(dir) || filepath.Dir(dir) == dir
}

func (a *App) pickFolder(title string) (string, error) {
	if a.programs.chooseFolder != nil {
		return a.programs.chooseFolder()
	}
	return wailsRuntime.OpenDirectoryDialog(a.appContext(), wailsRuntime.OpenDialogOptions{Title: title})
}

// GetConnectionEntry returns what to give a program so that it finds CullSnap.
func (a *App) GetConnectionEntry(id string) (ProgramEntry, error) {
	var none ProgramEntry
	manager, err := a.programManager()
	if err != nil {
		return none, err
	}
	c, ok := manager.Connection(id)
	if !ok {
		return none, errNoSuchProgram
	}
	command, err := a.command()
	if err != nil {
		return none, err
	}
	status, err := command.Status()
	if err != nil {
		return none, programError("look at the cullsnap command", err)
	}
	installed := status.State == install.Installed
	if c.Program == "script" {
		entry := ProgramEntry{Kind: entryScript}
		if installed {
			entry.Text = "cullsnap photos list --json --connection " + c.ID
		}
		return entry, nil
	}
	path := status.Path
	if !installed {
		// The app itself answers the same way.
		executable, err := thisExecutable()
		if err != nil {
			return none, programError("find CullSnap", err)
		}
		path = pipe.Lasting(executable, os.Getenv("APPIMAGE"), os.Getenv("APPDIR"))
		if install.Temporary(thisSystem, path) {
			return none, userError(install.ErrTemporary.Error())
		}
	}
	return programEntry(c.Program, path, c.ID, runtime.GOOS)
}

// programEntry writes what each kind of program reads. Their formats differ, and
// one that can be given a command gets one, so that no file has to be edited.
func programEntry(program, path, id, system string) (ProgramEntry, error) {
	arguments := []string{"mcp", "--connection", id}
	var add string
	switch program {
	case "claude-code":
		add = "claude mcp add --scope user cullsnap -- "
	case "codex":
		add = "codex mcp add cullsnap -- "
	case "copilot":
		add = "copilot mcp add cullsnap -- "
	}
	if add != "" {
		return ProgramEntry{Kind: entryCommand, Text: add + quoted(path, system) + " " + strings.Join(arguments, " ")}, nil
	}
	server := map[string]any{"command": path, "args": arguments}
	list := "mcpServers"
	if program == "vscode" {
		list, server["type"] = "servers", "stdio"
	}
	data, err := json.MarshalIndent(map[string]any{list: map[string]any{"cullsnap": server}}, "", "  ")
	if err != nil {
		return ProgramEntry{}, fmt.Errorf("failed to write the entry: %w", err)
	}
	return ProgramEntry{Kind: entrySettings, Text: string(data)}, nil
}

// The system and the file CullSnap runs as, which a test changes.
var thisSystem, thisExecutable = runtime.GOOS, os.Executable

// quoted writes a path as one word of a command. Windows names hold no double
// quote, but PowerShell reads a "$" or a backquote inside them, so such a path
// gets PowerShell's single quotes. Elsewhere single quotes keep everything.
func quoted(path, system string) string {
	if system == "windows" {
		// PowerShell takes curly quotes for straight ones.
		if strings.ContainsAny(path, "$`“”„") {
			for _, quote := range []string{"'", "‘", "’", "‚", "‛"} {
				path = strings.ReplaceAll(path, quote, quote+quote)
			}
			return "'" + path + "'"
		}
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

func (a *App) command() (install.Command, error) {
	layout, err := a.layout()
	if err != nil {
		return nil, err
	}
	command, err := install.New(filepath.Join(layout.Config, pipe.Folder, "install.json"))
	if err != nil {
		return nil, programError("look for the cullsnap command", err)
	}
	return command, nil
}

// GetCommandInstall says whether the `cullsnap` command is there.
func (a *App) GetCommandInstall() (CommandInstall, error) {
	var none CommandInstall
	if _, err := a.programManager(); err != nil {
		return none, err
	}
	command, err := a.command()
	if err != nil {
		return none, err
	}
	status, err := command.Status()
	if err != nil {
		return none, programError("look at the cullsnap command", err)
	}
	return CommandInstall{State: string(status.State), Path: status.Path, Removable: status.Removable, OnPath: status.OnPath}, nil
}

// InstallCommand puts the `cullsnap` command in place, or repairs it.
func (a *App) InstallCommand() error {
	return a.changeCommand("install the cullsnap command", install.Command.Install)
}

// RemoveCommand takes away what InstallCommand put there.
func (a *App) RemoveCommand() error {
	return a.changeCommand("remove the cullsnap command", install.Command.Remove)
}

func (a *App) changeCommand(doing string, change func(install.Command) error) (err error) {
	_, end, err := a.begin(doing)
	if err != nil {
		return err
	}
	defer end(&err)
	if _, err := a.programManager(); err != nil {
		return err
	}
	command, err := a.command()
	if err != nil {
		return err
	}
	if err := change(command); err != nil {
		if errors.Is(err, install.ErrForeign) {
			return errOtherCommand
		}
		logger.Log.Warn("app: failed to "+doing, slog.Any("error", err))
		// What install says is written for the person.
		return userError(err.Error())
	}
	return nil
}
