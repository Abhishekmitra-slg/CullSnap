package actiongen

import (
	"bytes"
	"cullsnap/internal/actions"
	"cullsnap/internal/connect/cli"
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
var reservedFlags = []string{"folder", "json", "connection", "help", "to", "timeout"}

// reservedWords are the commands that work without the app.
var reservedWords = []string{"status", "version", "help", "open", "mcp"}

// commandsOf makes one command for every tool that a program of the person's own
// may use.
func commandsOf(all []*actions.Action) ([]cli.Command, error) {
	var commands []cli.Command
	var errs []error
	for _, a := range all {
		if !forPrograms(a) {
			continue
		}
		command, err := commandOf(a)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.ID(), err))
			continue
		}
		commands = append(commands, command)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return commands, nil
}

// forPrograms reports whether a connected program can ever be offered the tool.
func forPrograms(a *actions.Action) bool {
	return a.Ready() && a.Operation("connection").Range.Most != ""
}

func commandOf(a *actions.Action) (cli.Command, error) {
	spec := a.Spec()
	in, _ := a.Schemas()
	command := cli.Command{
		Words: strings.Split(hyphens(a.ID()), "."),
		Tool:  a.ToolName(),
		Title: spec.Title,
		Help:  spec.Description,
	}
	if slices.Contains(reservedWords, command.Words[0]) {
		return command, fmt.Errorf("`cullsnap %s` is a command of its own", command.Words[0])
	}
	for _, name := range slices.Sorted(maps.Keys(in.Properties)) {
		property := in.Properties[name]
		required := slices.Contains(in.Required, name)
		if name == spec.Main {
			args, each, err := argsOf(name, property, required)
			if err != nil {
				return command, err
			}
			command.Args, command.Each = args, each
			continue
		}
		flag, err := flagOf(name, property, required)
		if err != nil {
			return command, err
		}
		command.Flags = append(command.Flags, flag)
	}
	taken := map[string]bool{}
	for _, flag := range slices.Concat(command.Flags, command.Each) {
		if slices.Contains(reservedFlags, flag.Name) || taken[flag.Name] {
			return command, fmt.Errorf("the flag --%s is taken", flag.Name)
		}
		taken[flag.Name] = true
	}
	return command, nil
}

// argsOf makes the plain arguments from the main parameter: one value, a list of
// values, or a list of records that have an id, whose other fields become flags.
func argsOf(name string, property *jsonschema.Schema, required bool) (*cli.Args, []cli.Flag, error) {
	args := &cli.Args{Field: name, Required: required, Help: property.Description}
	if typeOf(property) != "array" {
		kind, err := kindOf(name, property)
		args.Kind = kind
		return args, nil, err
	}
	args.Many = true
	item := property.Items
	if item == nil || typeOf(item) != "object" {
		kind, err := kindOf(name, item)
		args.Kind = kind
		return args, nil, err
	}
	id := item.Properties["id"]
	if id == nil || typeOf(id) != "string" {
		return nil, nil, fmt.Errorf("the records of %q need a text field id to be named by", name)
	}
	args.Item, args.Kind = "id", cli.Text
	var each []cli.Flag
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
	return args, each, nil
}

func flagOf(name string, property *jsonschema.Schema, required bool) (cli.Flag, error) {
	flag := cli.Flag{Name: hyphens(name), Field: name, Required: required, Help: property.Description}
	if typeOf(property) == "array" {
		flag.Many, property = true, property.Items
	}
	kind, err := kindOf(name, property)
	flag.Kind = kind
	return flag, err
}

func kindOf(name string, property *jsonschema.Schema) (cli.Kind, error) {
	if property != nil {
		switch typeOf(property) {
		case "string":
			return cli.Text, nil
		case "integer":
			return cli.Integer, nil
		case "number":
			return cli.Number, nil
		case "boolean":
			return cli.Switch, nil
		}
	}
	return "", fmt.Errorf("the parameter %q is not text, a number, a switch or a list of these, so a command can't take it", name)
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

var kindNames = map[cli.Kind]string{
	cli.Text: "Text", cli.Integer: "Integer", cli.Number: "Number", cli.Switch: "Switch",
}

// commandsFile writes the table of commands as Go.
func commandsFile(commands []cli.Command) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by tools/actiongen from internal/actions. DO NOT EDIT.\n\npackage cli\n\n")
	b.WriteString("var commands = []Command{\n")
	flags := func(field string, list []cli.Flag) {
		if len(list) == 0 {
			return
		}
		fmt.Fprintf(&b, "%s: []Flag{\n", field)
		for _, f := range list {
			fmt.Fprintf(&b, "{Name: %q, Field: %q, Kind: %s", f.Name, f.Field, kindNames[f.Kind])
			if f.Many {
				b.WriteString(", Many: true")
			}
			if f.Required {
				b.WriteString(", Required: true")
			}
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
		if a := c.Args; a != nil {
			fmt.Fprintf(&b, "Args: &Args{Field: %q", a.Field)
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
