//go:build darwin

package updater

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creativeprojects/go-selfupdate/update"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUpdatedBundleKeepsSignature updates a real app bundle the way the updater
// does, which replaces only the program inside it, then starts the app and
// checks that macOS accepts the bundle's signature afterwards.
//
// CI builds two versions and passes them in; see "Check that an in-app update
// keeps a valid signature" in .github/workflows/ci.yml.
func TestUpdatedBundleKeepsSignature(t *testing.T) {
	oldApp := os.Getenv("CULLSNAP_TEST_OLD_APP")
	newBinary := os.Getenv("CULLSNAP_TEST_NEW_BINARY")
	if oldApp == "" || newBinary == "" {
		t.Skip("needs two built app versions, set by CI")
	}

	starts := []struct {
		name string
		// start launches the app with the given home folder.
		start func(t *testing.T, app, home string)
	}{
		{
			// What "Restart" does after an update: run the program itself.
			name: "restarted by the app",
			start: func(t *testing.T, app, home string) {
				cmd := exec.Command(filepath.Join(app, "Contents", "MacOS", "CullSnap"))
				cmd.Env = append(os.Environ(), "HOME="+home)
				require.NoError(t, cmd.Start())
				exited := make(chan error, 1)
				go func() { exited <- cmd.Wait() }()
				t.Cleanup(func() {
					select {
					case err := <-exited:
						t.Errorf("the app ended by itself: %v", err)
					default:
						assert.NoError(t, cmd.Process.Kill())
						<-exited
					}
				})
			},
		},
		{
			// Quitting instead, then opening the app from Finder or the Dock.
			name: "opened through macOS",
			start: func(t *testing.T, app, home string) {
				out, err := exec.Command("open", "-n", "--env", "HOME="+home, app).CombinedOutput()
				require.NoError(t, err, string(out))
				t.Cleanup(func() {
					out, err := exec.Command("pkill", "-f", filepath.Join(app, "Contents", "MacOS")).CombinedOutput()
					assert.NoError(t, err, "the app was no longer running: %s", out)
				})
			},
		},
	}

	for _, tt := range starts {
		t.Run(tt.name, func(t *testing.T) {
			// macOS reports the program's path with symlinks resolved.
			dir, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			app := filepath.Join(dir, "CullSnap.app")
			out, err := exec.Command("ditto", oldApp, app).CombinedOutput()
			require.NoError(t, err, string(out))
			require.NoError(t, verifySignature(app), "the bundle must be valid before the update")

			program, err := os.ReadFile(newBinary)
			require.NoError(t, err)
			target := filepath.Join(app, "Contents", "MacOS", "CullSnap")
			// go-selfupdate's UpdateTo ends in this call.
			require.NoError(t, update.Apply(bytes.NewReader(program), update.Options{TargetPath: target}))
			t.Logf("signature right after the update: %v", verifySignature(app))

			home := t.TempDir()
			logPath := filepath.Join(home, "Library", "Application Support", "CullSnap", "cullsnap.log")
			tt.start(t, app, home)

			// The app checks its signature first thing at startup and says what it did.
			var log string
			require.Eventually(t, func() bool {
				data, err := os.ReadFile(logPath)
				log = string(data)
				return err == nil && (strings.Contains(log, "codesign: bundle re-signed successfully") ||
					strings.Contains(log, "codesign: bundle signature is valid") ||
					strings.Contains(log, "codesign: failed to re-sign bundle"))
			}, 90*time.Second, 500*time.Millisecond, "the app did not get through its signature check")

			for _, line := range strings.Split(log, "\n") {
				if strings.Contains(line, "codesign") {
					t.Log(line)
				}
			}
			assert.NoError(t, verifySignature(app), "the bundle must be valid once the updated app has started")
			// Long enough for macOS to end an app whose signature it rejects.
			time.Sleep(10 * time.Second)
		})
	}
}

// verifySignature runs the same check as the app does at startup.
func verifySignature(app string) error {
	out, err := exec.Command("codesign", "--verify", "--deep", "--strict", "--verbose=2", app).CombinedOutput()
	if err != nil {
		return &signatureError{output: strings.TrimSpace(string(out))}
	}
	return nil
}

type signatureError struct{ output string }

func (e *signatureError) Error() string { return "codesign: " + e.output }
