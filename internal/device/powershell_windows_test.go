//go:build windows

package device

import (
	"context"
	"cullsnap/internal/logger"
	"os"
	"strings"
	"testing"
	"time"
)

// TestPowerShellRunsWithoutWindow checks that hiding the console does not break
// the scripts: they set the console encoding, which fails without any console.
func TestPowerShellRunsWithoutWindow(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	const encodingScript = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Write-Output "Zo$([char]0xEB)"`

	for name, script := range map[string]string{
		"devices": detectScript, "drives": storageDetectScript, "encoding": encodingScript,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			out, err := runPowerShell(ctx, script)
			if err != nil {
				t.Fatal(err)
			}
			if name == "encoding" && !strings.Contains(string(out), "Zoë") {
				t.Fatalf("output = %q, want UTF-8 %q", out, "Zoë")
			}
		})
	}
}
