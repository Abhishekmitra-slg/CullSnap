package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/assistant"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/connection"
	"cullsnap/internal/logger"
	"cullsnap/internal/review"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Requests: what a caller asks the person to do. The person does it with the
// same dialog as always, so a request is answered by seeing the step happen and
// never by what the window says about it.

// requestsChanged tells the window to read the waiting requests of connected
// programs again.
const requestsChanged = "requests:changed"

// afterFunc is a variable so that a test need not wait for a request to run out.
var afterFunc = time.AfterFunc

// askedRequests are the requests the window was shown, as they were shown.
type askedRequests struct {
	mu   sync.Mutex
	byID map[string]assistant.RequestEvent
}

// showRequest puts a new request before the person: in the conversation it was
// made in, or else among those of connected programs.
func (a *App) showRequest(id string, run int64) {
	waiting := a.review.Requests().Waiting()
	at := slices.IndexFunc(waiting, func(w review.Waiting) bool { return w.ID == id })
	if at < 0 {
		return
	}
	event := requestEvent(&waiting[at])
	m := a.conversationManager()
	if m != nil {
		if shown, name, ours := m.Asked(run, event); ours {
			shown.Title = requestTitle(name, &waiting[at].Detail, a.peopleNames(&waiting[at].Detail))
			shown.Title += requestEffect(&waiting[at].Detail)
			a.asked.mu.Lock()
			if a.asked.byID == nil {
				a.asked.byID = map[string]assistant.RequestEvent{}
			}
			a.asked.byID[id] = shown
			a.asked.mu.Unlock()
			a.emit(assistant.EventRequest, shown)
			// A request runs out without anything happening, so look again then.
			afterFunc(review.AssistantRequestLife+time.Second, a.closeEndedRequests)
			return
		}
	}
	a.emit(requestsChanged)
}

func requestEvent(w *review.Waiting) assistant.RequestEvent {
	return assistant.RequestEvent{
		ID: w.ID, State: assistant.RequestOpen, Reason: w.Reason,
		Kind: w.Kind, Folder: w.Folder, Files: w.Files, Scope: w.Scope, People: w.People, Name: w.Name, Value: w.Value,
	}
}

// requestTitle is CullSnap's own sentence about a request.
func requestTitle(who string, d *review.Detail, people []string) string {
	photos := fmt.Sprintf("%d photos", d.Count)
	if d.Count == 1 {
		photos = "1 photo"
	}
	switch d.Kind {
	case actions.AskRejects:
		rejects := fmt.Sprintf("%d rejected photos", d.Count)
		if d.Count == 1 {
			rejects = "1 rejected photo"
		}
		return fmt.Sprintf("%s asks to move %s aside.", who, rejects)
	case actions.AskSimilar:
		shots := fmt.Sprintf("%d similar shots", d.Count)
		if d.Count == 1 {
			shots = "1 similar shot"
		}
		return fmt.Sprintf("%s asks to move %s aside.", who, shots)
	case actions.AskExport:
		return fmt.Sprintf("%s asks to export %s.", who, photos)
	case actions.AskKeep:
		return fmt.Sprintf("%s asks to keep one more of a group of similar shots.", who)
	case actions.AskRatings:
		return fmt.Sprintf("%s asks you to settle the stars that differ on %s.", who, photos)
	case actions.AskName:
		return fmt.Sprintf("%s asks to name %s “%s”.", who, people[0], d.Name)
	case actions.AskHide:
		return fmt.Sprintf("%s asks to hide %s.", who, people[0])
	case actions.AskMerge:
		return fmt.Sprintf("%s asks to merge %s into %s.", who, people[0], people[1])
	case actions.AskOpen:
		return fmt.Sprintf("%s asks to open the folder “%s”.", who, filepath.Base(d.Files[0]))
	case actions.AskImport:
		return fmt.Sprintf("%s asks you to add photos from a camera or card.", who)
	case actions.AskCloud:
		return fmt.Sprintf("%s asks you to add photos from a cloud account.", who)
	case actions.AskInstall:
		return fmt.Sprintf("%s asks you to download CullSnap's models.", who)
	case actions.AskShow:
		return fmt.Sprintf("%s asks you to open Settings, %s.", who, sectionNames[d.Name])
	case actions.AskSetting:
		turn := "off"
		if d.Value == "true" {
			turn = "on"
		}
		return fmt.Sprintf("%s asks to turn %s “%s”.", who, turn, settingNames[d.Name])
	}
	which := map[string]string{"picked": "your picked photos", "all": "all photos"}[d.Scope]
	if which == "" {
		which = "the photos not analyzed yet"
	}
	return fmt.Sprintf("%s asks to analyze %s with your AI provider.", who, which)
}

// The names that Settings has on screen for what can be asked about.
var (
	sectionNames = map[string]string{
		"general": "General", "appearance": "Appearance", "import": "Import", "export": "Export", "ai": "AI",
		"aiAnalysis": "AI analysis", "aiProviders": "AI providers", "aiUse": "Use and cost", "storage": "Storage",
	}
	settingNames = map[string]string{
		"ratingsInXMP":        "Save star ratings beside the photos",
		"useNativeSips":       "Use native macOS HEIC decoder",
		"aiScoringEnabled":    "AI analysis",
		"keepAIEngineRunning": "Keep the description model loaded",
		"exportSidecars":      "Export .xmp files",
		"exportLiveVideo":     "Export the video of a Live Photo",
		"exportRAW":           "Export the RAW file of a picked JPEG or HEIC",
		"exportDatePrefix":    "Put the date taken before exported names",
	}
)

// peopleNames returns what the person calls the people of a request. They are
// for the window only and never go to a caller.
func (a *App) peopleNames(d *review.Detail) []string {
	if len(d.People) == 0 {
		return nil
	}
	clusters, err := a.store.GetAllFaceClusters(d.Folder)
	if err != nil {
		logger.Log.Warn("app: the people of a request could not be read", slog.Any("error", err))
	}
	names := make([]string, len(d.People))
	for i, number := range d.People {
		names[i] = "someone"
		for j := range clusters {
			if clusters[j].ID == int64(number) {
				names[i] = clusters[j].Label
			}
		}
	}
	return names
}

// closeRequest shows a request of a conversation as answered.
func (a *App) closeRequest(id, outcome string) {
	a.asked.mu.Lock()
	event, shown := a.asked.byID[id]
	delete(a.asked.byID, id)
	a.asked.mu.Unlock()
	if !shown {
		a.emit(requestsChanged)
		return
	}
	event.State, event.Outcome = assistant.RequestClosed, outcome
	a.emit(assistant.EventRequest, event)
}

// settle answers the requests that a step of the person has fulfilled.
func (a *App) settle(outcome string, fulfilled func(review.Detail) bool) {
	for _, id := range a.review.Requests().Settle(outcome, fulfilled) {
		logger.Log.Debug("app: a request was fulfilled", slog.String("request", id))
		a.closeRequest(id, outcome)
	}
}

func (a *App) movedForRequest(kind, dir string, files int) {
	a.settle(fmt.Sprintf("Moved. Files: %d", files), func(d review.Detail) bool {
		return d.Kind == kind && filepath.Clean(d.Folder) == filepath.Clean(dir)
	})
}

func (a *App) exportedForRequest(exported []string) {
	if len(exported) == 0 {
		return
	}
	a.settle(fmt.Sprintf("Exported. Files: %d", len(exported)), func(d review.Detail) bool {
		return d.Kind == actions.AskExport && slices.ContainsFunc(d.Files, func(file string) bool {
			return slices.Contains(exported, file)
		})
	})
}

func (a *App) paidRunForRequest(dir string) {
	a.settle("The analysis was started", func(d review.Detail) bool {
		return d.Kind == actions.AskPaid && filepath.Clean(d.Folder) == filepath.Clean(dir)
	})
}

// requestsAllowed refuses where neither kind of caller is part of this version.
func requestsAllowed() error {
	if os.Getenv(agentsSwitch) != "1" && os.Getenv(pipe.Switch) != "1" {
		return errAssistantsOff
	}
	return nil
}

// GetAgentRequests returns the requests that wait for the person, of assistants
// and of connected programs, the oldest first.
func (a *App) GetAgentRequests() (requests []assistant.RequestEvent, err error) {
	if err := requestsAllowed(); err != nil {
		return nil, err
	}
	_, end, err := a.begin("reading the requests")
	if err != nil {
		return nil, err
	}
	defer end(&err)
	names, folders := map[string]string{}, map[string]string{}
	connections, err := a.store.Connections()
	if err != nil {
		return nil, fmt.Errorf("failed to read the connected programs: %w", err)
	}
	for i := range connections {
		names[connections[i].ID], folders[connections[i].ID] = connections[i].Name, connections[i].Folders
	}
	waiting := a.review.Requests().Waiting()
	requests = []assistant.RequestEvent{}
	for i := range waiting {
		a.asked.mu.Lock()
		event, shown := a.asked.byID[waiting[i].ID]
		a.asked.mu.Unlock()
		if !shown {
			event = requestEvent(&waiting[i])
			who := "A program"
			if name, connected := names[waiting[i].Caller]; connected {
				if name = strings.TrimSpace(name); name != "" {
					who = name
				}
				event.From = who
				event.Made = waiting[i].Made.UTC().Format(time.RFC3339)
				event.Ends = waiting[i].Made.Add(review.ProgramRequestLife).UTC().Format(time.RFC3339)
			}
			event.Title = requestTitle(who, &waiting[i].Detail, a.peopleNames(&waiting[i].Detail))
			event.Title += requestEffect(&waiting[i].Detail)
			// A program that may see the shown folder follows it, so opening
			// one gives it that folder.
			if waiting[i].Kind == actions.AskOpen && folders[waiting[i].Caller] == connection.FolderShown {
				event.Title += " " + who + " can then look at the photos in it."
			}
		}
		requests = append(requests, event)
	}
	return requests, nil
}

// DeclineAgentRequest records that the person will not take a step that was
// asked for. The caller is told, and is not to ask again.
func (a *App) DeclineAgentRequest(id string) (err error) {
	if err := requestsAllowed(); err != nil {
		return err
	}
	_, end, err := a.begin("declining a request")
	if err != nil {
		return err
	}
	defer end(&err)
	if !a.review.Requests().Answer(id, actions.RequestDeclined, "The person declined") {
		a.closeRequest(id, "No longer waiting")
		return nil
	}
	a.closeRequest(id, "Declined")
	return nil
}

// changedForRequest answers the requests for a change that the person has made
// in a folder. about says whether one is about what was changed.
func (a *App) changedForRequest(kind string, about func(review.Detail) bool) {
	a.settle("Done", func(d review.Detail) bool { return d.Kind == kind && about(d) })
}

// AcknowledgeAgentRequest records that the window opened Settings for a request
// to show them. Opening a page grants and changes nothing, so the window's word
// is enough here, and no other kind of request can be answered this way.
func (a *App) AcknowledgeAgentRequest(id string) (err error) {
	if err := requestsAllowed(); err != nil {
		return err
	}
	_, end, err := a.begin("answering a request")
	if err != nil {
		return err
	}
	defer end(&err)
	shows := func(w review.Waiting) bool { return w.ID == id && w.Kind == actions.AskShow }
	if slices.ContainsFunc(a.review.Requests().Waiting(), shows) {
		if a.review.Requests().Answer(id, actions.RequestDone, "Settings were opened") {
			a.closeRequest(id, "Opened")
		}
	}
	return nil
}

func (a *App) openedForRequest(dir string) {
	a.changedForRequest(actions.AskOpen, func(d review.Detail) bool {
		return len(d.Files) == 1 && filepath.Clean(d.Files[0]) == filepath.Clean(dir)
	})
}

// broughtForRequest answers a request for a step that has no details to match.
func (a *App) broughtForRequest(kind string) {
	a.changedForRequest(kind, func(review.Detail) bool { return true })
}

func (a *App) settingForRequest(key, value string) {
	a.changedForRequest(actions.AskSetting, func(d review.Detail) bool { return d.Name == key && d.Value == value })
}

// namedForRequest answers a request to name a person. A caller is not to believe
// that its name was taken if the person gave another, and is not told which.
func (a *App) namedForRequest(clusterID int, label string) {
	asked := func(same bool) func(review.Detail) bool {
		return func(d review.Detail) bool {
			return d.Kind == actions.AskName && slices.Contains(d.People, clusterID) &&
				(strings.TrimSpace(d.Name) == strings.TrimSpace(label)) == same
		}
	}
	a.settle("Done", asked(true))
	a.settle("The person chose another name", asked(false))
}

// requestEffect adds to a card what the step does beyond what its sentence says.
func requestEffect(d *review.Detail) string {
	if d.Kind != actions.AskSetting || d.Name != "ratingsInXMP" || d.Value != "true" {
		return ""
	}
	return " From then on CullSnap keeps the stars in small .xmp files beside the photos, " +
		"and reads the stars from .xmp files that are already there. It asks before it makes files for stars you gave earlier."
}

// Why a card lost its buttons.
const (
	ranOut            = "Ran out, ask again"
	conversationEnded = "Conversation ended"
)

// endedAs is what a card says of a request that is no longer waiting.
var endedAs = map[string]string{
	actions.RequestDone: "Done", actions.RequestDeclined: "Declined",
	actions.RequestExpired: ranOut, actions.RequestClosed: conversationEnded,
}

// closeEndedRequests shows as closed the cards of requests that can no longer be
// answered, each with what became of its own request.
func (a *App) closeEndedRequests() {
	_, end, err := a.begin("closing old requests")
	if err != nil {
		return // the app is closing
	}
	defer end(&err)
	a.asked.mu.Lock()
	shown := slices.Collect(maps.Keys(a.asked.byID))
	a.asked.mu.Unlock()
	for _, id := range shown {
		state := a.review.Requests().State(id)
		if state == actions.RequestWaiting || state == actions.RequestRunning {
			continue
		}
		why, known := endedAs[state]
		if !known {
			why = "No longer waiting"
		}
		a.closeRequest(id, why)
	}
}
