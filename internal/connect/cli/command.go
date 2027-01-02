// Package cli holds the commands of `cullsnap`, one for every tool that a
// program of the person's own may use. The table of them is generated from the
// list of actions (commands_gen.go, made by `make generate`), so that a new tool
// has its command without anybody writing one. It runs in the app: it reads the
// line that `cullsnap` sends, calls the tool and writes the answer.
package cli

import "cullsnap/internal/connect/command"

// Commands returns every command, sorted by its words. The caller must not
// change them.
func Commands() []command.Command { return commands }
