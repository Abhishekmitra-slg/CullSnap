package agent

import "time"

// The times a conversation is held to (design-agents.md 7.5). They are not settings.
// ConsentVersion is the version of what the setup sheet says a person agrees
// to: where their photos go and what an assistant sees. A change there raises
// it, and the person is asked again.
const ConsentVersion = 1

const (
	// StartTimeout bounds the start of an agent; FirstStartTimeout the first one
	// after an install, when the system checks the new files.
	StartTimeout      = 30 * time.Second
	FirstStartTimeout = time.Minute
	// ToolsTimeout is how long an agent may take to ask for CullSnap's tools
	// after its session began.
	ToolsTimeout = 15 * time.Second
	// SignInTimeout is how long a sign-in in the browser may take.
	SignInTimeout = 5 * time.Minute
	// TurnLimit bounds one turn's working time.
	TurnLimit = 15 * time.Minute
	// IdleLimit ends a conversation that is not used.
	IdleLimit = 15 * time.Minute
	// CancelGrace is how long a cancelled turn may take to return, and CloseGrace
	// how long a program may take to end by itself.
	CancelGrace = 5 * time.Second
	CloseGrace  = 2 * time.Second
)

// How much one conversation may ask of CullSnap (design-agents.md 7.5). The
// person can grant the same amount again.
const (
	CallsPerTurn       = 200
	CallsPerSession    = 2000
	PicturesPerSession = 300
)
