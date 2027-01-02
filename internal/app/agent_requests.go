package app

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/assistant"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/logger"
	"cullsnap/internal/review"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Requests: what a caller asks the person to do. The person does it with the
// same dialog as always, so a request is answered by seeing the step happen and
// never by what the window says about it.

// requestsChanged tells the window to read the waiting requests of connected
// programs again.
const requestsChanged = "requests:changed"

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
			shown.Title = requestTitle(name, &waiting[at].Detail)
			a.asked.mu.Lock()
			if a.asked.byID == nil {
				a.asked.byID = map[string]assistant.RequestEvent{}
			}
			a.asked.byID[id] = shown
			a.asked.mu.Unlock()
			a.emit(assistant.EventRequest, shown)
			return
		}
	}
	a.emit(requestsChanged)
}

func requestEvent(w *review.Waiting) assistant.RequestEvent {
	return assistant.RequestEvent{
		ID: w.ID, State: assistant.RequestOpen, Reason: w.Reason,
		Kind: w.Kind, Folder: w.Folder, Files: w.Files, Scope: w.Scope,
	}
}

// requestTitle is CullSnap's own sentence about a request.
func requestTitle(who string, d *review.Detail) string {
	photos := fmt.Sprintf("%d photos", d.Count)
	if d.Count == 1 {
		photos = "1 photo"
	}
	switch d.Kind {
	case actions.AskRejects:
		return fmt.Sprintf("%s asks to move %s you rejected aside.", who, photos)
	case actions.AskSimilar:
		return fmt.Sprintf("%s asks to move %s of similar shots aside.", who, photos)
	case actions.AskExport:
		return fmt.Sprintf("%s asks to export %s.", who, photos)
	}
	which := map[string]string{"picked": "your picked photos", "all": "all photos"}[d.Scope]
	if which == "" {
		which = "the photos not analyzed yet"
	}
	return fmt.Sprintf("%s asks to analyze %s with your AI provider.", who, which)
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
	names := map[string]string{}
	connections, err := a.store.Connections()
	if err != nil {
		return nil, fmt.Errorf("failed to read the connected programs: %w", err)
	}
	for i := range connections {
		names[connections[i].ID] = connections[i].Name
	}
	waiting := a.review.Requests().Waiting()
	requests = []assistant.RequestEvent{}
	for i := range waiting {
		a.asked.mu.Lock()
		event, shown := a.asked.byID[waiting[i].ID]
		a.asked.mu.Unlock()
		if !shown {
			event = requestEvent(&waiting[i])
			who := strings.TrimSpace(names[waiting[i].Caller])
			if who == "" {
				who = "A program"
			}
			event.Title = requestTitle(who, &waiting[i].Detail)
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
