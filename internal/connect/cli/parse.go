package cli

import (
	"cullsnap/internal/actions"
	"cullsnap/internal/connect/command"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// call is a command line, read.
type call struct {
	command *command.Command // nil to list the commands
	params  map[string]any
	json    bool
	help    bool
	to      string // the folder for pictures, which the program writes itself
}

// An id of a photo; anything else named as a photo is a path.
var photoID = regexp.MustCompile(`^p[0-9]+$`)

func wrong(format string, args ...any) error {
	return actions.Errorf(actions.CodeInvalid, format, args...)
}

// read makes the parameters of a call from a command line. dir is where it was
// typed and input what came in, for "-" and "--input -".
func read(args []string, dir string, input []byte) (call, error) {
	var c call
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		return c, nil
	}
	for i := range commands {
		words := commands[i].Words
		if len(args) >= len(words) && slices.Equal(args[:len(words)], words) {
			c.command, args = &commands[i], args[len(words):]
			break
		}
	}
	if c.command == nil {
		return c, wrong("there is no command %q; `cullsnap help` lists them", strings.Join(args[:min(2, len(args))], " "))
	}
	err := c.fill(args, dir, input)
	return c, err
}

// fill reads what follows the command's words.
func (c *call) fill(args []string, dir string, input []byte) error {
	c.params = map[string]any{}
	record := map[string]any{} // what the flags say of every record
	var plain []string
	var folder string
	var whole, onlyPlain bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case onlyPlain || !strings.HasPrefix(arg, "-") || arg == "-":
			plain = append(plain, arg)
			continue
		case arg == "--":
			onlyPlain = true
			continue
		case arg == "-h" || arg == "--help":
			c.help = true
			continue
		case !strings.HasPrefix(arg, "--"):
			return wrong("there is no flag %s", arg)
		}
		name, value, joined := strings.Cut(arg[2:], "=")
		// next is the value of a flag that takes one.
		next := func() error {
			if joined {
				return nil
			}
			if i+1 >= len(args) {
				return wrong("--%s needs a value", name)
			}
			i++
			value = args[i]
			return nil
		}
		switch name {
		case "json":
			c.json = true
		case "folder", "to", "input":
			if err := next(); err != nil {
				return err
			}
			switch name {
			case "folder":
				folder = absolute(dir, value)
			case "to":
				c.to = value
			default:
				if value != "-" {
					return wrong("--input takes - only, for the parameters as JSON on standard input")
				}
				whole = true
			}
		default:
			into, flag := c.params, flagNamed(c.command.Flags, name)
			if flag == nil {
				into, flag = record, flagNamed(c.command.Each, name)
			}
			if flag == nil {
				return wrong("there is no flag --%s", name)
			}
			if flag.Kind == command.Switch && !joined {
				value = "true"
			} else if err := next(); err != nil {
				return err
			}
			typed, err := convert(flag.Kind, value)
			if err != nil {
				return wrong("--%s: %v", name, err)
			}
			if flag.Many {
				list, _ := into[flag.Field].([]any)
				list = append(list, typed)
				typed = list
			}
			into[flag.Field] = typed
		}
	}
	if c.help {
		return nil
	}
	if whole {
		if len(plain) > 0 || len(c.params) > 0 || len(record) > 0 {
			return wrong("with --input - every parameter comes from standard input")
		}
		if err := json.Unmarshal(input, &c.params); err != nil || c.params == nil {
			return wrong("standard input is not a JSON object")
		}
	} else if err := c.plain(plain, record, dir, input); err != nil {
		return err
	}
	if folder != "" {
		c.params[actions.FolderParam] = folder
	}
	return nil
}

// plain puts the plain arguments into the parameter they fill.
func (c *call) plain(plain []string, record map[string]any, dir string, input []byte) error {
	var values []string
	for _, value := range plain {
		if value != "-" {
			values = append(values, value)
			continue
		}
		for line := range strings.Lines(string(input)) {
			if line = strings.TrimRight(line, "\r\n"); line != "" {
				values = append(values, line)
			}
		}
	}
	args := c.command.Args
	switch {
	case args == nil && len(values) > 0:
		return wrong("this command takes flags only")
	case args == nil || len(values) == 0:
		if args != nil && args.Item != "" {
			return wrong("name at least one photo")
		}
		return nil
	case !args.Many && len(values) > 1:
		return wrong("this command takes one argument")
	}
	// A command works where it was typed, not in the folder CullSnap shows, so
	// that a bare file name can't mean another photo of the same name. The help
	// of the parameters that take paths says so.
	paths := strings.Contains(args.Help, "path")
	list := make([]any, len(values))
	for i, value := range values {
		if paths && !photoID.MatchString(value) {
			value = absolute(dir, value)
		}
		typed, err := convert(args.Kind, value)
		if err != nil {
			return wrong("%v", err)
		}
		if args.Item != "" {
			one := map[string]any{args.Item: typed}
			for field, each := range record {
				one[field] = each
			}
			typed = one
		}
		list[i] = typed
	}
	if args.Many {
		c.params[args.Field] = list
	} else {
		c.params[args.Field] = list[0]
	}
	return nil
}

func absolute(dir, path string) string {
	if path == "" || dir == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

func flagNamed(flags []command.Flag, name string) *command.Flag {
	for i := range flags {
		if flags[i].Name == name {
			return &flags[i]
		}
	}
	return nil
}

func convert(kind command.Kind, value string) (any, error) {
	var typed any
	var err error
	switch kind {
	case command.Integer:
		typed, err = strconv.Atoi(value)
	case command.Number:
		typed, err = strconv.ParseFloat(value, 64)
	case command.Switch:
		typed, err = strconv.ParseBool(value)
	default:
		return value, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%q is not %s", value, want[kind])
	}
	return typed, nil
}

var want = map[command.Kind]string{command.Integer: "a whole number", command.Number: "a number", command.Switch: "true or false"}
