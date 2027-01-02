// Package bridge is the small process an agent starts to reach CullSnap's tools:
// "CullSnap --agent-bridge". It proves to the running app that it belongs to a
// session and then only copies bytes, so it knows nothing about the protocol
// spoken over it and never needs to match the version of the app.
//
// It imports the standard library only, and reread, which does too. It has to start fast, and it must not
// touch the data folders, the log or the database of the app it belongs to.
package bridge

import (
	"cullsnap/internal/reread"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

const (
	// Flag is the only argument that makes the program act as a bridge.
	Flag = "--agent-bridge"
	// SocketEnv names the variable holding the path of the app's socket, or its
	// port on the loopback address.
	SocketEnv = "CULLSNAP_BRIDGE_SOCKET"
	// SecretEnv names the variable holding the session's secret. It is passed in
	// the environment because other users can read a program's arguments.
	SecretEnv = "CULLSNAP_BRIDGE_SECRET" // #nosec G101 -- the name of a variable, not a secret
	// Version is the version of the handshake.
	Version = 1
	// Accepted is the line the app answers a good handshake with.
	Accepted = "ok\n"

	dialTimeout      = 5 * time.Second
	handshakeTimeout = 10 * time.Second
)

// Hello is the one line the bridge sends before anything else.
type Hello struct {
	V      int    `json:"v"`
	Secret string `json:"secret"`
}

// Main runs the bridge if the arguments ask for it, and then reports the exit
// code of the program. It must be called before anything else in main, so that a
// bridge never opens a window or the app's data.
func Main(args []string) (code int, ran bool) {
	if len(args) != 2 || args[1] != Flag {
		return 0, false
	}
	if err := run(os.Getenv(SocketEnv), os.Getenv(SecretEnv), os.Stdin, os.Stdout); err != nil {
		// Standard output belongs to the protocol, and the agent keeps standard error.
		fmt.Fprintln(os.Stderr, "cullsnap bridge:", err)
		return 1, true
	}
	return 0, true
}

func run(socket, secret string, in io.Reader, out io.Writer) error {
	if socket == "" || secret == "" {
		return errors.New("this mode is for agents started by CullSnap")
	}
	// A locked program on Linux is given a port of this computer in place of a
	// socket's path. Nothing but the loopback address is taken for one.
	network := "unix"
	if strings.HasPrefix(socket, "127.0.0.1:") {
		network = "tcp4"
	}
	conn, err := net.DialTimeout(network, socket, dialTimeout) // #nosec G704 -- a local socket named by the CullSnap that started this
	if err != nil {
		return fmt.Errorf("failed to reach CullSnap: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if err := handshake(conn, secret); err != nil {
		return err
	}

	// Plain copies with no buffering of their own: a slow agent slows the app
	// down, and memory stays flat.
	done := make(chan error, 2)
	go func() { // agent to app: the end of standard input ends the bridge
		_, err := io.Copy(conn, in)
		done <- err
	}()
	go func() { // app to agent: the end of the connection ends the bridge
		_, err := io.Copy(out, reread.Conn(conn))
		done <- err
	}()
	if err := <-done; err != nil {
		return fmt.Errorf("connection to CullSnap broke: %w", err)
	}
	return nil
}

func handshake(conn net.Conn, secret string) error {
	if err := conn.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return fmt.Errorf("failed to limit the handshake: %w", err)
	}
	hello, err := json.Marshal(Hello{V: Version, Secret: secret}) // #nosec G117 -- sending the secret to the app is the point
	if err != nil {
		return fmt.Errorf("failed to encode the handshake: %w", err)
	}
	if _, err := conn.Write(append(hello, '\n')); err != nil {
		return fmt.Errorf("failed to greet CullSnap: %w", err)
	}
	// Exactly the answer and not a byte more, which already belongs to the protocol.
	answer := make([]byte, len(Accepted))
	if _, err := io.ReadFull(conn, answer); err != nil {
		return fmt.Errorf("CullSnap refused the connection: %w", err)
	}
	if string(answer) != Accepted {
		return errors.New("CullSnap refused the connection")
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return fmt.Errorf("failed to lift the handshake's limit: %w", err)
	}
	return nil
}
