package actiongen

import (
	"bytes"
	"cullsnap/internal/actions"
	"cullsnap/internal/connect/command"
	"cullsnap/internal/permission"
	"errors"
	"fmt"
	"go/format"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// reservedFlags belong to every command or to the ones that wait or write files,
// so no parameter may take their name.
var reservedFlags = []string{"folder", "json", "connection", "help", "to", "timeout", "input"}

// reservedWords are the commands that work without the app.
var reservedWords = []string{"status", "version", "help", "open", "mcp"}

// waiting are the commands that ask again until the app has an answer.
var waiting = []string{"requests wait", "jobs wait"}

// commandsOf makes one command for every tool that a program of the person's own
// may use.
func commandsOf(all []*actions.Action) ([]command.Command, error) {
	var commands []command.Command
	var errs []error
	for _, a := range all {
		if !forPrograms(a) {
			continue
		}
		made, err := commandOf(a)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.ID(), err))
			continue
		}
		commands = append(commands, made)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return commands, nil
}

// forPrograms reports whether a connected program can ever be offered the tool.
func forPrograms(a *actions.Action) bool {
	return a.Ready() && a.Operation(permission.Connection).Range.Most != permission.Deny
}

func commandOf(a *actions.Action) (command.Command, error) {
	spec := a.Spec()
	in, _ := a.Schemas()
	made := command.Command{
		Words: strings.Split(hyphens(a.ID()), "."),
		Tool:  a.ToolName(),
		Title: spec.Title,
		Help:  spec.Description,

		Pictures: spec.Pictures > 0,
	}
	words := strings.Join(made.Words, " ")
	if slices.Contains(reservedWords, made.Words[0]) || slices.Contains(waiting, words) {
		return made, fmt.Errorf("`cullsnap %s` is a command of its own", words)
	}
	for _, name := range slices.Sorted(maps.Keys(in.Properties)) {
		property := in.Properties[name]
		required := slices.Contains(in.Required, name)
		if name == spec.Main {
			args, each, err := argsOf(name, property, required)
			if err != nil {
				return made, err
			}
			made.Args, made.Each = args, each
			continue
		}
		flag, err := flagOf(name, property, required)
		if err != nil {
			return made, err
		}
		made.Flags = append(made.Flags, flag)
	}
	taken := map[string]bool{}
	for _, flag := range slices.Concat(made.Flags, made.Each) {
		if slices.Contains(reservedFlags, flag.Name) || taken[flag.Name] {
			return made, fmt.Errorf("the flag --%s is taken", flag.Name)
		}
		taken[flag.Name] = true
	}
	return made, nil
}

// argsOf makes the plain arguments from the main parameter: one value, a list of
// values, or a list of records that have an id, whose other fields become flags.
func argsOf(name string, property *jsonschema.Schema, required bool) (*command.Args, []command.Flag, error) {
	args := &command.Args{Field: name, Required: required, Help: property.Description}
	if typeOf(property) != "array" {
		kind, values, err := kindOf(name, property)
		args.Kind, args.Values = kind, values
		args.Paths = name == "id"
		return args, nil, err
	}
	args.Many = true
	item := property.Items
	if item == nil || typeOf(item) != "object" {
		kind, values, err := kindOf(name, item)
		args.Kind, args.Values = kind, values
		args.Paths = name == "ids"
		return args, nil, err
	}
	id := item.Properties["id"]
	if id == nil || typeOf(id) != "string" {
		return nil, nil, fmt.Errorf("the records of %q need a text field id to be named by", name)
	}
	// The arguments are the ids, so they are described as the id is.
	args.Item, args.Kind, args.Help = "id", command.Text, id.Description
	var each []command.Flag
	for _, field := range slices.Sorted(maps.Keys(item.Properties)) {
		if field == "id" {
			continue
		}
		flag, err := flagOf(field, item.Properties[field], slices.Contains(item.Required, field))
		if err != nil {
			return nil, nil, err
		}
		if flag.Many {
			return nil, nil, fmt.Errorf("the records of %q can't hold a list", name)
		}
		each = append(each, flag)
	}
	args.Paths = true
	return args, each, nil
}

func flagOf(name string, property *jsonschema.Schema, required bool) (command.Flag, error) {
	flag := command.Flag{Name: hyphens(name), Field: name, Required: required, Help: property.Description}
	if typeOf(property) == "array" {
		flag.Many, property = true, property.Items
	}
	kind, values, err := kindOf(name, property)
	flag.Kind, flag.Values = kind, values
	return flag, err
}

// kindOf returns what a value is and, for one of a fixed list, the list.
func kindOf(name string, property *jsonschema.Schema) (command.Kind, []string, error) {
	var kind command.Kind
	if property != nil {
		switch typeOf(property) {
		case "string":
			kind = command.Text
		case "integer":
			kind = command.Integer
		case "number":
			kind = command.Number
		case "boolean":
			kind = command.Switch
		}
	}
	if kind == "" {
		return "", nil, fmt.Errorf("the parameter %q is not text, a number, a switch or a list of these, so a command can't take it", name)
	}
	var values []string
	for _, value := range property.Enum {
		text, ok := value.(string)
		if !ok {
			return "", nil, fmt.Errorf("the parameter %q has fixed values that are not text", name)
		}
		values = append(values, text)
	}
	return kind, values, nil
}

// typeOf returns the one type of a schema. A value that may also be left out
// ("null", as a Go pointer or slice is) counts as its type.
func typeOf(s *jsonschema.Schema) string {
	if s.Type != "" {
		return s.Type
	}
	types := slices.DeleteFunc(slices.Clone(s.Types), func(t string) bool { return t == "null" })
	if len(types) == 1 {
		return types[0]
	}
	return ""
}

func hyphens(name string) string { return strings.ReplaceAll(name, "_", "-") }

var kindNames = map[command.Kind]string{
	command.Text: "command.Text", command.Integer: "command.Integer",
	command.Number: "command.Number", command.Switch: "command.Switch",
}

// values writes the fixed values of a flag or an argument.
func values(b *bytes.Buffer, list []string) {
	if len(list) == 0 {
		return
	}
	b.WriteString(", Values: []string{")
	for _, value := range list {
		fmt.Fprintf(b, "%q,", value)
	}
	b.WriteString("}")
}

// commandsFile writes the table of commands as Go.
func commandsFile(commands []command.Command) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by tools/actiongen from internal/actions. DO NOT EDIT.\n\npackage cli\n\n")
	b.WriteString("import \"cullsnap/internal/connect/command\"\n\n")
	b.WriteString("var commands = []command.Command{\n")
	flags := func(field string, list []command.Flag) {
		if len(list) == 0 {
			return
		}
		fmt.Fprintf(&b, "%s: []command.Flag{\n", field)
		for _, f := range list {
			fmt.Fprintf(&b, "{Name: %q, Field: %q, Kind: %s", f.Name, f.Field, kindNames[f.Kind])
			if f.Many {
				b.WriteString(", Many: true")
			}
			if f.Required {
				b.WriteString(", Required: true")
			}
			values(&b, f.Values)
			fmt.Fprintf(&b, ", Help: %q},\n", f.Help)
		}
		b.WriteString("},\n")
	}
	for i := range commands {
		c := &commands[i]
		b.WriteString("{\nWords: []string{")
		for i, word := range c.Words {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%q", word)
		}
		fmt.Fprintf(&b, "},\nTool: %q,\nTitle: %q,\nHelp: %q,\n", c.Tool, c.Title, c.Help)
		if c.Pictures {
			b.WriteString("Pictures: true,\n")
		}
		if a := c.Args; a != nil {
			fmt.Fprintf(&b, "Args: &command.Args{Field: %q", a.Field)
			if a.Item != "" {
				fmt.Fprintf(&b, ", Item: %q", a.Item)
			}
			fmt.Fprintf(&b, ", Kind: %s", kindNames[a.Kind])
			if a.Many {
				b.WriteString(", Many: true")
			}
			if a.Required {
				b.WriteString(", Required: true")
			}
			values(&b, a.Values)
			if a.Paths {
				b.WriteString(", Paths: true")
			}
			fmt.Fprintf(&b, ", Help: %q},\n", a.Help)
		}
		flags("Flags", c.Flags)
		flags("Each", c.Each)
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
	source, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("failed to format the commands: %w", err)
	}
	return source, nil
}
