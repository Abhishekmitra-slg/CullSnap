package vlm

import (
	"context"
	"cullsnap/internal/logger"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// roleEnv makes the test binary play the engine, or a CullSnap that starts one.
const roleEnv = "CULLSNAP_VLM_TEST_ROLE"

func TestMain(m *testing.M) {
	switch os.Getenv(roleEnv) {
	case "":
		dir, err := os.MkdirTemp("", "cullsnap-vlm-test")
		if err == nil {
			err = logger.Init(filepath.Join(dir, "test.log"))
		}
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		os.Exit(m.Run())
	case "engine":
		playEngine()
	case "owner":
		playOwner()
	}
}

// playEngine answers health checks like llama-server.
func playEngine() {
	port := "0"
	for i, arg := range os.Args {
		if arg == "--port" {
			port = os.Args[i+1]
		}
	}
	http.HandleFunc("/health", func(http.ResponseWriter, *http.Request) {})
	server := &http.Server{Addr: "127.0.0.1:" + port, ReadHeaderTimeout: time.Second}
	time.AfterFunc(2*time.Minute, func() { os.Exit(1) }) // in case a test fails to stop it
	fmt.Println(server.ListenAndServe())
}

// playOwner starts an engine and ends without stopping it, like a crash.
func playOwner() {
	os.Setenv(roleEnv, "engine")
	b := NewLlamaCppBackend(testBinary(), testBinary(), ModelEntry{Name: "m"})
	b.recordDir = engineRecordDir // in the folder the test starts this process in
	if err := b.Start(context.Background()); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	os.Exit(0)
}

func newProcessBackend(t *testing.T) (b *LlamaCppBackend, cullsnapDir string) {
	t.Helper()
	t.Setenv(roleEnv, "engine")
	cullsnapDir = t.TempDir()
	b = NewLlamaCppBackend(testBinary(), testBinary(), ModelEntry{Name: "m"})
	b.recordDir = filepath.Join(cullsnapDir, engineRecordDir)
	t.Cleanup(func() { _ = b.Stop(context.Background()) })
	return b, cullsnapDir
}

func records(t *testing.T, cullsnapDir string) []engineRecord {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(cullsnapDir, engineRecordDir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	found := make([]engineRecord, len(paths))
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &found[i]); err != nil {
			t.Fatal(err)
		}
	}
	return found
}

func waitUntilGone(t *testing.T, id processID) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); id.isRunning(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d still runs", id.PID)
		}
	}
}

// A second start must not lose track of the first process, which would keep
// gigabytes of memory until the computer restarts.
func TestLlamaCppBackendSecondStartStopsFirst(t *testing.T) {
	b, _ := newProcessBackend(t)
	if err := b.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	first, err := identify(b.cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if p, err := os.FindProcess(int(first.PID)); err == nil {
			_ = p.Kill()
		}
	})
	if err := b.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if first.isRunning() {
		t.Error("the first engine still runs")
	}
}

func TestEngineRecordFollowsEngine(t *testing.T) {
	b, dir := newProcessBackend(t)
	if err := b.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	found := records(t, dir)
	if len(found) != 1 || int(found[0].Engine.PID) != b.cmd.Process.Pid || int(found[0].Owner.PID) != os.Getpid() {
		t.Fatalf("records = %+v", found)
	}

	// Its owner, this process, still runs.
	if err := StopLeftoverEngines(dir); err != nil {
		t.Fatal(err)
	}
	if err := b.Health(t.Context()); err != nil {
		t.Errorf("an engine in use was stopped: %v", err)
	}

	if err := b.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if found := records(t, dir); len(found) != 0 {
		t.Errorf("records after Stop = %+v", found)
	}
}

func TestStopLeftoverEngines(t *testing.T) {
	dir := t.TempDir()
	if err := StopLeftoverEngines(dir); err != nil {
		t.Errorf("without records: %v", err)
	}

	owner := exec.CommandContext(t.Context(), testBinary())
	owner.Dir = dir
	owner.Env = append(os.Environ(), roleEnv+"=owner")
	// Not CombinedOutput, which would wait for the engine that is left over.
	if err := owner.Run(); err != nil {
		t.Fatal(err)
	}
	found := records(t, dir)
	if len(found) != 1 || !found[0].Engine.isRunning() {
		t.Fatalf("the test needs one engine that is left over, got %+v", found)
	}

	broken := filepath.Join(dir, engineRecordDir, engineRecordPrefix+"1"+engineRecordSuffix)
	if err := os.WriteFile(broken, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := StopLeftoverEngines(dir); err != nil {
		t.Fatal(err)
	}
	waitUntilGone(t, found[0].Engine)
	if found := records(t, dir); len(found) != 0 {
		t.Errorf("records left: %+v", found)
	}
}

// The system reuses process numbers, so a record can point at another program.
func TestStopLeftoverEnginesSparesOtherPrograms(t *testing.T) {
	b, dir := newProcessBackend(t)
	b.recordDir = ""
	if err := b.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	other, err := identify(b.cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	other.StartedAt -= time.Hour.Milliseconds()
	data, err := json.Marshal(engineRecord{Engine: other, Owner: other})
	if err != nil {
		t.Fatal(err)
	}
	recordDir := filepath.Join(dir, engineRecordDir)
	if err := os.MkdirAll(recordDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(recordDir, "engine-1.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := StopLeftoverEngines(dir); err != nil {
		t.Fatal(err)
	}
	if err := b.Health(t.Context()); err != nil {
		t.Errorf("a program with a reused number was stopped: %v", err)
	}
	if found := records(t, dir); len(found) != 0 {
		t.Errorf("records left: %+v", found)
	}
}

func testBinary() string {
	path, err := os.Executable()
	if err != nil {
		panic(err)
	}
	return path
}
