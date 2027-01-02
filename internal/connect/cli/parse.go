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
	"time"
)

// call is a command line, read.
type call struct {
	command *command.Command // nil to list the commands
	params  map[string]any
	json    bool
	help    bool
	to      string // the folder for pictures, which the program writes itself
	// wait is how long `requests wait` asks again; 0 for every other command.
	wait time.Duration
}

// `requests wait` is `requests status` asked until the person has answered.
var waitWords = []string{"requests", "wait"}

const (
	defaultWait = 10 * time.Minute
	longestWait = 24 * time.Hour // no request lives longer
)

// An id of a photo; anything else named as a photo is a path.
var photoID = regexp.MustCompile(`^p[0-9]+$`)

// Several ids in one word, which people type for a flag given once. No file is
// named like that, so they are read as that many.
var photoIDList = regexp.MustCompile(`^p[0-9]+(,p[0-9]+)+$`)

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
	if len(args) >= len(waitWords) && slices.Equal(args[:len(waitWords)], waitWords) {
		c.wait, args = defaultWait, append([]string{"requests", "status"}, args[len(waitWords):]...)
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
	if err == nil && !c.help && c.command.Pictures && c.to == "" {
		err = wrong("add --to <folder> to save the pictures")
	}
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
		case arg == "-" && !onlyPlain:
			for line := range strings.Lines(string(input)) {
				if line = strings.TrimRight(line, "\r\n"); line != "" {
					plain = append(plain, line)
				}
			}
			continue
		case onlyPlain || !strings.HasPrefix(arg, "-"):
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
		case "folder", "to", "input", "timeout":
			if err := next(); err != nil {
				return err
			}
			// An empty value is most often a script's variable that is not set.
			if value == "" {
				return wrong("--%s is empty", name)
			}
			switch name {
			case "folder":
				folder = value
			case "timeout":
				if c.wait == 0 {
					return wrong("there is no flag --timeout")
				}
				wait, err := time.ParseDuration(value)
				if err != nil || wait <= 0 || wait > longestWait {
					return wrong("--timeout takes a time up to 24h, such as 90s or 15m")
				}
				c.wait = wait
			case "to":
				if !c.command.Pictures {
					return wrong("there is no flag --to")
				}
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
				if photoIDList.MatchString(value) {
					for _, id := range strings.Split(value, ",") {
						list = append(list, id)
					}
				} else {
					list = append(list, typed)
				}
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
	} else {
		if err := c.plain(plain, record); err != nil {
			return err
		}
		if err := c.needed(record); err != nil {
			return err
		}
	}
	if folder != "" {
		c.params[actions.FolderParam] = folder
	}
	return c.resolve(dir)
}

// needed says which flag is missing, in the words of the command line. The app
// would refuse the call too, but in the words of the tool.
func (c *call) needed(record map[string]any) error {
	for _, flag := range c.command.Flags {
		if _, given := c.params[flag.Field]; flag.Required && !given {
			return wrong("--%s is needed: %s", flag.Name, flag.Help)
		}
	}
	for _, flag := range c.command.Each {
		if _, given := record[flag.Field]; flag.Required && !given {
			return wrong("--%s is needed: %s", flag.Name, flag.Help)
		}
	}
	return nil
}

// resolve makes the paths among the parameters start where the command was
// typed, not in the folder CullSnap shows, so that a bare file name can't mean
// another photo of the same name.
func (c *call) resolve(dir string) error {
	var failed error
	full := func(value any, mayBeID bool) any {
		path, ok := value.(string)
		switch {
		case !ok || path == "" || mayBeID && photoID.MatchString(path):
			return value // what is wrong with it the app says
		case filepath.IsAbs(path):
			return path
		case !filepath.IsAbs(dir):
			failed = wrong("give %q in full: the folder you are in is not known", path)
			return value
		}
		return filepath.Join(dir, path)
	}
	if folder, ok := c.params[actions.FolderParam]; ok {
		if folder == "" {
			return wrong("folder is empty")
		}
		c.params[actions.FolderParam] = full(folder, false)
	}
	args := c.command.Args
	if args == nil || !args.Paths {
		return failed
	}
	if one, ok := c.params[args.Field].(string); ok && !args.Many {
		c.params[args.Field] = full(one, true)
	}
	given, _ := c.params[args.Field].([]any)
	for i, value := range given {
		if record, ok := value.(map[string]any); ok && args.Item != "" {
			if named, ok := record[args.Item]; ok {
				record[args.Item] = full(named, true)
			}
			continue
		}
		given[i] = full(value, true)
	}
	return failed
}

// plain puts the plain arguments into the parameter they fill.
func (c *call) plain(values []string, record map[string]any) error {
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
	list := make([]any, len(values))
	for i, value := range values {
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
