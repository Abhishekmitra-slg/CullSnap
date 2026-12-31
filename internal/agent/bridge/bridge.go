// Package bridge is a THROWAWAY TRIAL of the process an agent starts to reach CullSnap.
package bridge

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

const (
	Flag      = "--agent-bridge"
	SocketEnv = "CULLSNAP_BRIDGE_SOCKET"
	SecretEnv = "CULLSNAP_BRIDGE_SECRET"
)

// Hello is the first line the bridge sends.
type Hello struct {
	V      int    `json:"v"`
	Secret string `json:"secret"`
	PID    int    `json:"pid"`
}

// Main runs the bridge if the arguments ask for it. It must come before anything else in main.
func Main(args []string) (code int, ran bool) {
	if len(args) != 2 || args[1] != Flag {
		return 0, false
	}
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "cullsnap bridge:", err)
		return 1, true
	}
	return 0, true
}

func run(in io.Reader, out io.Writer) error {
	conn, err := net.DialTimeout("unix", os.Getenv(SocketEnv), 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	b, _ := json.Marshal(Hello{V: 1, Secret: os.Getenv(SecretEnv), PID: os.Getpid()})
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return err
	}
	r := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := r.ReadString('\n')
	if err != nil {
		return fmt.Errorf("CullSnap closed the connection: %w", err)
	}
	if line != "ok\n" {
		return fmt.Errorf("refused")
	}
	_ = conn.SetReadDeadline(time.Time{})
	done := make(chan error, 2)
	go func() { // agent -> app; the end of stdin ends the bridge
		_, err := io.Copy(conn, in)
		done <- err
	}()
	go func() { // app -> agent; the end of the socket ends the bridge
		_, err := io.Copy(out, r)
		done <- err
	}()
	return <-done
}
