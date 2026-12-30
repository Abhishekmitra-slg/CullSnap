//go:build windows

package hiddenexec

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

const (
	roleEnv         = "CULLSNAP_HIDDENEXEC_ROLE"
	detachedProcess = 0x00000008 // Win32 DETACHED_PROCESS
)

// TestMain lets the test binary play the processes TestConsoleWindow needs.
func TestMain(m *testing.M) {
	switch role := os.Getenv(roleEnv); role {
	case "":
		os.Exit(m.Run())
	case "report":
		hwnd, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		fmt.Printf("window=%t", hwnd != 0)
	case "plain", "hidden":
		cmd := exec.Command(os.Args[0])
		if role == "hidden" {
			cmd = CommandContext(context.Background(), os.Args[0])
		}
		cmd.Env = append(os.Environ(), roleEnv+"=report")
		out, err := cmd.CombinedOutput()
		if err != nil {
			fmt.Printf("launch failed: %v: ", err)
		}
		fmt.Print(string(out))
	}
}

// TestConsoleWindow starts a console program from a parent that has no console,
// as the CullSnap GUI does. The "plain" case proves the test can see the bug.
func TestConsoleWindow(t *testing.T) {
	for role, want := range map[string]string{"plain": "window=true", "hidden": "window=false"} {
		t.Run(role, func(t *testing.T) {
			parent := exec.Command(os.Args[0])
			parent.Env = append(os.Environ(), roleEnv+"="+role)
			parent.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess}
			out, err := parent.CombinedOutput()
			if err != nil {
				t.Fatalf("parent failed: %v: %s", err, out)
			}
			if got := strings.TrimSpace(string(out)); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
