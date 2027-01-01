// Package cli holds the commands of `cullsnap`, one for every tool that a
// program of the person's own may use. The table of them is generated from the
// list of actions (commands_gen.go, made by `make generate`), so that a new tool
// has its command without anybody writing one.
package cli

// Kind is what a flag or an argument takes.
type Kind string

// The kinds. An action whose parameters are anything else gets no command, and
// the generator fails, so that nobody writes a second parser by hand.
const (
	Text    Kind = "text"
	Integer Kind = "integer"
	Number  Kind = "number"
	Switch  Kind = "switch" // true or false
)

// Flag is one parameter given as --name.
type Flag struct {
	Name     string // "min-stars"
	Field    string // "min_stars", as the tool's parameter is called
	Kind     Kind
	Many     bool // may be given more than once
	Required bool
	Help     string
}

// Args are the plain arguments of a command.
type Args struct {
	Field string // the tool's parameter they fill
	// Item is set where the parameter is a list of records: each argument is
	// this field of one record, and the flags in Each apply to all of them.
	Item     string
	Kind     Kind
	Many     bool
	Required bool
	Help     string
}

// Command is one line that a person or a script can run.
type Command struct {
	Words []string // {"photos", "list"}
	Tool  string   // "photos_list"
	Title string
	Help  string
	Args  *Args // nil where every parameter is a flag
	Flags []Flag
	Each  []Flag // fields of the records of Args, the same for every one
}

// Commands returns every command, sorted by its words. The caller must not
// change them.
func Commands() []Command { return commands }
