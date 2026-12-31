// Throwaway: starts a real agent, names the bridge as its MCP server and prints what happens.
package main

import (
	"bufio"
	"cullsnap/trial/harness"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func main() {
	exe, args := os.Args[1], os.Args[2:]
	dir, _ := os.MkdirTemp("", "cs")
	begin := time.Now()
	say := func(f string, a ...any) { fmt.Printf("%6.2fs "+f+"\n", append([]any{time.Since(begin).Seconds()}, a...)...) }
	s, err := harness.Start(filepath.Join(dir, "r"), func(m string) { say("  [mcp] %s", m) })
	if err != nil {
		panic(err)
	}
	cwd := filepath.Join(dir, "work")
	_ = os.Mkdir(cwd, 0o700)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = cwd
	cmd.Stderr = os.Stderr
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		say("start failed: %v", err)
		os.Exit(1)
	}
	defer cmd.Process.Kill()
	send := func(id int, method string, p any) {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": p})
		_, _ = in.Write(append(b, '\n'))
	}
	got := make(chan map[string]any, 100)
	go func() {
		r := bufio.NewReaderSize(out, 1<<20)
		for {
			l, err := r.ReadBytes('\n')
			if err != nil {
				close(got)
				return
			}
			x := string(l)
			if len(x) > 1800 {
				x = x[:1800] + "..."
			}
			say("<- %s", x)
			var m map[string]any
			if json.Unmarshal(l, &m) == nil {
				got <- m
			}
		}
	}()
	wait := func(id float64) map[string]any {
		t := time.After(25 * time.Second)
		for {
			select {
			case m, ok := <-got:
				if !ok {
					say("agent closed its output")
					return nil
				}
				if m["id"] == id && m["method"] == nil {
					return m
				}
			case <-t:
				say("no answer to %v", id)
				return nil
			}
		}
	}
	send(1, "initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}, "clientInfo": map[string]any{"name": "cullsnap", "version": "0"}})
	wait(1)
	send(2, "session/new", map[string]any{"cwd": cwd, "mcpServers": []any{map[string]any{"name": "cullsnap", "command": exe, "args": []string{"--agent-bridge"},
		"env": []any{map[string]string{"name": "CULLSNAP_BRIDGE_SOCKET", "value": s.Path}, map[string]string{"name": "CULLSNAP_BRIDGE_SECRET", "value": s.Secret}}}}})
	m := wait(2)
	if r, ok := m["result"].(map[string]any); ok {
		send(3, "session/prompt", map[string]any{"sessionId": r["sessionId"], "prompt": []any{map[string]any{"type": "text", "text": "hello"}}})
		wait(3)
	}
	time.Sleep(2 * time.Second)
	say("bridge connections: %d refused: %d", s.Conns.Load(), s.Refused.Load())
}
