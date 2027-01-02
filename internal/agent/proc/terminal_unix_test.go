//go:build linux || darwin

package proc

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const typeOnTerminal = `echo typed > /dev/tty && echo reached the terminal`

// tryTerminal plays a CullSnap started from a terminal: it reaches that terminal
// from a program started as usual, and from one started as an agent is.
func tryTerminal() {
	run := func(started bool) {
		var out bytes.Buffer
		cmd, err := command("/bin/sh", []string{"-c", typeOnTerminal})
		if err != nil {
			fmt.Println(err)
			return
		}
		cmd.Stdout, cmd.Stderr = &out, &out
		if started {
			_, err = startTree(cmd)
		} else {
			err = cmd.Start()
		}
		if err == nil {
			err = cmd.Wait()
		}
		fmt.Printf("agent=%v: %q %v\n", started, out.String(), err)
	}
	run(false)
	run(true)
}

func TestAProgramHasNoTerminalToTypeInto(t *testing.T) {
	master, terminal := openTerminal(t)
	defer func() { _ = master.Close() }()
	defer func() { _ = terminal.Close() }()
	// What is written has to be read: macOS holds a program that ends until the
	// terminal has taken all of it.
	go func() { _, _ = io.Copy(io.Discard, master) }()
	self, err := os.Executable()
	require.NoError(t, err)

	var out bytes.Buffer
	cmd, err := command(self, nil)
	require.NoError(t, err)
	cmd.Env = append(os.Environ(), role+"=terminal")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal, &out, &out
	// The terminal is the one this program was started from.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	require.NoError(t, cmd.Start())
	require.NoError(t, cmd.Wait())

	assert.Contains(t, out.String(), `agent=false: "reached the terminal\n"`, "it fails without the session too")
	assert.Contains(t, out.String(), "agent=true: ")
	assert.NotContains(t, out.String(), `agent=true: "reached`)
}
