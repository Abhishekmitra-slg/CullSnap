// Package command says what a command of `cullsnap` is. It holds no generated
// code, so that the generator, which imports it, still builds when the generated
// table is missing or broken and can write it anew.
package command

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
	Values   []string // where only these are taken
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
	Values   []string
	// Paths is set where an argument is the id of a photo or else its path.
	Paths bool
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
	// Pictures marks a tool that answers with pictures, which need --to.
	Pictures bool
}
