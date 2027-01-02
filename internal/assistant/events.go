package assistant

// The events the window is sent, as frontend/src/assistant/types.ts declares
// them. They carry facts; every sentence is made in the window.
const (
	EventState    = "agent:state"
	EventText     = "agent:text"
	EventStep     = "agent:step"
	EventProposal = "agent:proposal"
	EventLimit    = "agent:limit"
	EventUsage    = "agent:usage"
	EventShow     = "agent:show"
	EventRefused  = "agent:refused"
	EventCost     = "agent:cost"
	EventRequest  = "agent:request"
)

// StateEvent says where the session is.
type StateEvent struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// TextEvent is the next piece of what the assistant writes. It is untrusted.
type TextEvent struct {
	Turn int    `json:"turn"`
	Text string `json:"text"`
}

// StepEvent is one tool call, sent when it starts and again when it is done.
type StepEvent struct {
	Turn   int    `json:"turn"`
	ID     string `json:"id"`
	Action string `json:"action"`
	Photos int    `json:"photos"`
	Done   bool   `json:"done"`
}

// The actions of a step.
const (
	StepLook    = "look"
	StepRead    = "read"
	StepSuggest = "suggest"
	StepMark    = "mark"
	StepOther   = "other"
)

// ProposalEvent sums up the suggestions of one turn.
type ProposalEvent struct {
	Turn    int    `json:"turn"`
	Run     int64  `json:"run"`
	Picks   int    `json:"picks"`
	Rejects int    `json:"rejects"`
	Ratings int    `json:"ratings"`
	Yours   int    `json:"yours"`
	Changed int    `json:"changed"`
	State   string `json:"state"`
	Applied int    `json:"applied,omitempty"`
	// Marked counts the marks the assistant set itself that can be taken back.
	Marked int `json:"marked,omitempty"`
}

// LimitEvent says that a limit was reached.
type LimitEvent struct {
	Turn int    `json:"turn"`
	What string `json:"what"`
	More int    `json:"more"`
	// Limit is the amount in cents that a conversation has used up, and Provider
	// whose budget for the month is used up.
	Limit    int    `json:"limit,omitempty"`
	Provider string `json:"provider,omitempty"`
}

// The limits.
const (
	LimitCalls       = "calls"
	LimitPictures    = "pictures"
	LimitSuggestions = "suggestions"
	LimitTime        = "time"
	// LimitBudget is the money of CullSnap's own assistant.
	LimitBudget = "budget"
	// LimitMonth is its provider's budget for the month.
	LimitMonth = "month"
)

// UsageEvent says how far the limits are used.
type UsageEvent struct {
	Calls       int `json:"calls"`
	MaxCalls    int `json:"maxCalls"`
	Pictures    int `json:"pictures"`
	MaxPictures int `json:"maxPictures"`
}

// CostEvent says what a conversation with CullSnap's own assistant has cost and
// may cost, in cents. What was spent is rounded up.
type CostEvent struct {
	Spent int `json:"spent"`
	Limit int `json:"limit"`
}

// ShowEvent offers to show photos. Nothing changes until the person clicks.
type ShowEvent struct {
	Turn  int      `json:"turn"`
	Files []string `json:"files"`
}

// The states of a request as the window shows it.
const (
	RequestOpen   = "open"
	RequestClosed = "closed"
)

// RequestEvent is a step that a caller asks the person to take. Title is
// CullSnap's own sentence and Reason the caller's words.
type RequestEvent struct {
	Turn    int      `json:"turn"` // 0 for a connected program
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Reason  string   `json:"reason,omitempty"`
	State   string   `json:"state"`
	Outcome string   `json:"outcome,omitempty"`
	Kind    string   `json:"kind"`
	Folder  string   `json:"folder"`
	Files   []string `json:"files,omitempty"`
	Scope   string   `json:"scope,omitempty"` // of a paid analysis
	People  []int    `json:"people,omitempty"`
	Value   string   `json:"value,omitempty"`
	Name    string   `json:"name,omitempty"`
	// Of a connected program only, whose card is in Activity: its name, when it
	// asked and when the request ends.
	From string `json:"from,omitempty"`
	Made string `json:"made,omitempty"`
	Ends string `json:"ends,omitempty"`
}

// TurnEvent names only a turn.
type TurnEvent struct {
	Turn int `json:"turn"`
}
