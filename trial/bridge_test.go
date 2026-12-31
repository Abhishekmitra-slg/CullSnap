package trial

import (
	"bufio"
	"bytes"
	"context"
	"cullsnap/trial/harness"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func exe(t *testing.T) string {
	e := os.Getenv("CULLSNAP_EXE")
	if e == "" {
		t.Skip("CULLSNAP_EXE not set")
	}
	return e
}

func start(t *testing.T, dir string) *harness.Server {
	s, err := harness.Start(dir, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func env(s *harness.Server, secret, data string) []string {
	return append(os.Environ(), "CULLSNAP_BRIDGE_SOCKET="+s.Path, "CULLSNAP_BRIDGE_SECRET="+secret, "CULLSNAP_DATA_DIR="+data)
}

func call(t *testing.T, in io.Writer, out *bufio.Reader, id int, method string) map[string]any {
	_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":`+string(rune('0'+id))+`,"method":"`+method+`","params":{"protocolVersion":"2025-06-18"}}`+"\n")
	line, err := out.ReadBytes('\n')
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	if bytes.Contains(line, []byte("\r")) {
		t.Fatal("line ends were changed")
	}
	var m map[string]any
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func session(t *testing.T, cmd *exec.Cmd) {
	in, _ := cmd.StdinPipe()
	o, _ := cmd.StdoutPipe()
	var errb bytes.Buffer
	cmd.Stderr = &errb
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	out := bufio.NewReaderSize(o, 1<<16)
	call(t, in, out, 1, "initialize")
	first := time.Since(begin)
	call(t, in, out, 2, "tools/list")
	mid := time.Now()
	m := call(t, in, out, 3, "tools/call")
	data := m["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["data"].(string)
	if b, _ := base64.StdEncoding.DecodeString(data); !bytes.Equal(b, harness.Picture) {
		t.Fatal("picture damaged")
	}
	pic := time.Since(mid)
	n := 200
	mid = time.Now()
	for range n {
		call(t, in, out, 4, "tools/list")
	}
	t.Logf("start to first answer %v, 3 MB picture %v, small call %v", first, pic, time.Since(mid)/time.Duration(n))
	_ = in.Close()
	wait(t, cmd, "stdin closed")
}

func wait(t *testing.T, cmd *exec.Cmd, why string) error {
	done := make(chan error, 1)
	begin := time.Now()
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		t.Logf("%s: bridge ended after %v (%v)", why, time.Since(begin), err)
		return err
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("%s: bridge did not end", why)
		return nil
	}
}

func TestRoundTrip(t *testing.T) {
	e := exe(t)
	s := start(t, filepath.Join(t.TempDir(), "r"))
	data := filepath.Join(t.TempDir(), "data")
	cmd := exec.Command(e, "--agent-bridge")
	cmd.Env = env(s, s.Secret, data)
	session(t, cmd)
	if _, err := os.Stat(data); err == nil {
		t.Error("the bridge touched the data folder")
	}
}

func TestWrongSecret(t *testing.T) {
	e := exe(t)
	s := start(t, filepath.Join(t.TempDir(), "r"))
	cmd := exec.Command(e, "--agent-bridge")
	cmd.Env = env(s, "wrong", t.TempDir())
	in, _ := cmd.StdinPipe()
	defer in.Close()
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := wait(t, cmd, "wrong secret"); err == nil || out.Len() > 0 || s.Conns.Load() != 0 {
		t.Fatal("was not refused", err, out.String())
	}
}

func TestAppCloses(t *testing.T) {
	e := exe(t)
	s := start(t, filepath.Join(t.TempDir(), "r"))
	cmd := exec.Command(e, "--agent-bridge")
	cmd.Env = env(s, s.Secret, t.TempDir())
	in, _ := cmd.StdinPipe()
	defer in.Close()
	o, _ := cmd.StdoutPipe()
	_ = cmd.Start()
	call(t, in, bufio.NewReader(o), 1, "initialize")
	s.Close()
	_ = wait(t, cmd, "app closed the socket")
}

// The way agents written for Node start a server, from a path with spaces and other letters.
func TestOddPathAndShell(t *testing.T) {
	e := exe(t)
	dir := filepath.Join(t.TempDir(), "Prögram Files (x)", "日本")
	_ = os.MkdirAll(dir, 0o755)
	odd := filepath.Join(dir, "CullSnap"+filepath.Ext(e))
	b, err := os.ReadFile(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(odd, b, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Run("direct", func(t *testing.T) {
		s := start(t, filepath.Join(t.TempDir(), "sö"))
		cmd := exec.Command(odd, "--agent-bridge")
		cmd.Env = env(s, s.Secret, t.TempDir())
		session(t, cmd)
	})
	t.Run("node", func(t *testing.T) {
		s := start(t, filepath.Join(t.TempDir(), "r"))
		cmd := exec.Command("node", "-e", `const c=require('child_process').spawn(process.argv[1],['--agent-bridge'],{stdio:['pipe','pipe','inherit'],shell:false,windowsHide:true});process.stdin.pipe(c.stdin);c.stdout.pipe(process.stdout);c.on('exit',x=>process.exit(x))`, odd)
		cmd.Env = env(s, s.Secret, t.TempDir())
		session(t, cmd)
	})
	t.Run("cmd", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip()
		}
		s := start(t, filepath.Join(t.TempDir(), "r"))
		cmd := exec.Command("node", "-e", `const c=require('child_process').spawn('"'+process.argv[1]+'"',['--agent-bridge'],{stdio:['pipe','pipe','inherit'],shell:true,windowsHide:true});process.stdin.pipe(c.stdin);c.stdout.pipe(process.stdout);c.on('exit',x=>process.exit(x))`, odd)
		cmd.Env = env(s, s.Secret, t.TempDir())
		session(t, cmd)
	})
}

func TestSocketPathLimit(t *testing.T) {
	base := t.TempDir()
	for _, n := range []int{80, 95, 100, 103, 104, 106, 107, 108, 120, 200} {
		pad := n - len(base) - 1 - 1 - 13
		if pad < 1 {
			continue
		}
		s, err := harness.Start(filepath.Join(base, strings.Repeat("d", pad)), func(string) {})
		l := 0
		if s != nil {
			l = len(s.Path)
			s.Close()
			if _, err := os.Stat(s.Path); err == nil {
				t.Log("socket file stays after close")
			}
		}
		t.Logf("%s: want %d got %d err %v", runtime.GOOS, n, l, err)
	}
}

func TestStaleSocketFile(t *testing.T) {
	// A crash leaves the file. Can it be removed, and does dialling it fail at once?
	s := start(t, filepath.Join(t.TempDir(), "r"))
	s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	e := exe(t)
	cmd := exec.CommandContext(ctx, e, "--agent-bridge")
	cmd.Env = env(s, s.Secret, t.TempDir())
	begin := time.Now()
	out, err := cmd.CombinedOutput()
	t.Logf("no app there: %v after %v: %s", err, time.Since(begin), out)
	if err == nil {
		t.Fatal("expected a failure")
	}
}
