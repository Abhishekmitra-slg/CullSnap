// Package pipe is what `cullsnap` does: reach the running app, prove which
// connection it is, and copy bytes. It imports the standard library only, so that
// it starts fast and never touches the app's data.
package pipe

const (
	// Version is the version of the handshake.
	Version = 1
	// MaxHello bounds the greeting, which carries a command's arguments.
	MaxHello = 64 << 10
	// Accepted is the line the app answers a good greeting with. A refusal is
	// "no <code> <sentence>". A connection that is closed without a word means
	// that the app is busy or ending, not that it is not running. The greeting
	// must be sent without waiting: on Windows a program that has sent nothing
	// can miss that its connection was closed.
	Accepted = "ok\n"
)

// The ways a connection is used.
const (
	ModeMCP = "mcp"
	ModeCLI = "cli"
)

// The codes of a refusal.
const (
	CodeUnknown = "unknown" // wrong connection or wrong secret, on purpose the same
	CodePaused  = "paused"
	CodeBusy    = "busy"
	CodeVersion = "version"
	CodeConsent = "consent" // the person has to agree again
)

// Hello is the one line sent before anything else.
type Hello struct {
	V          int      `json:"v"`
	Connection string   `json:"connection"`
	Secret     string   `json:"secret"`
	Mode       string   `json:"mode"`
	Args       []string `json:"args,omitempty"` // of a command
	Dir        string   `json:"dir,omitempty"`  // where the command was typed
	TTY        bool     `json:"tty,omitempty"`
	Width      int      `json:"width,omitempty"`
}
