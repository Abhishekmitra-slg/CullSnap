package lock

import (
	"context"
	"cullsnap/internal/hiddenexec"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The test's own program is CullSnap here: it locks itself and becomes another.
func TestMain(m *testing.M) {
	if code, ran := Main(os.Args); ran {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestTheSystemHoldsTheLock(t *testing.T) {
	if !Available() {
		t.Skip("this kernel has no lock that is enough")
	}
	outside, inside, work := t.TempDir(), t.TempDir(), t.TempDir()
	photo := filepath.Join(outside, "photo.txt")
	own := filepath.Join(inside, "program.txt")
	require.NoError(t, os.WriteFile(photo, []byte("the photo"), 0o600))
	require.NoError(t, os.WriteFile(own, []byte("its own"), 0o600))
	rules := Rules{Read: []string{inside}, Write: []string{work}}

	run := func(program string, args ...string) (string, error) {
		path, wrapped, err := Command(rules, program, args)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := hiddenexec.CommandContext(ctx, path, wrapped...)
		cmd.Dir = work
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := run("/bin/cat", own)
	require.NoError(t, err, out)
	assert.Equal(t, "its own", out)

	tries := map[string][]string{
		"read":    {"/bin/cat", photo},
		"list":    {"/bin/ls", outside},
		"write":   {"/bin/sh", "-c", `echo x > "$1"`, "sh", filepath.Join(outside, "new.txt")},
		"empty":   {"/usr/bin/truncate", "-s", "0", photo},
		"remove":  {"/bin/rm", "-f", photo},
		"move":    {"/bin/mv", photo, filepath.Join(work, "moved.txt")},
		"a child": {"/bin/sh", "-c", `/bin/sh -c "cat '$1'"`, "sh", photo},
		// Nor does it reach files through a program outside the lock.
		"another process": {"/bin/ls", "/proc/" + strconv.Itoa(os.Getpid()) + "/root" + outside},
	}
	// What another program was told is closed to it too. Root may read that all
	// the same on new kernels, and the output is dropped: it can hold secrets.
	if os.Geteuid() != 0 {
		tries["environment"] = []string{"/bin/sh", "-c", `cat "$1" > /dev/null`, "sh", "/proc/" + strconv.Itoa(os.Getpid()) + "/environ"}
	}
	for name, try := range tries {
		out, err := run(try[0], try[1:]...)
		assert.Error(t, err, "%s: %s", name, out)
		assert.NotContains(t, out, "the photo", name)
	}
	data, err := os.ReadFile(photo)
	require.NoError(t, err)
	assert.Equal(t, "the photo", string(data))
	assert.NoFileExists(t, filepath.Join(outside, "new.txt"))

	out, err = run("/bin/sh", "-c", "echo x > made.txt && cat made.txt > /dev/null")
	require.NoError(t, err, out)
	assert.FileExists(t, filepath.Join(work, "made.txt"))
}

func TestAMissingFolderStartsNothingUnderTheLock(t *testing.T) {
	if !Available() {
		t.Skip("this kernel has no lock that is enough")
	}
	path, args, err := Command(Rules{Read: []string{"/no/such/folder"}}, "/bin/echo", []string{"ran"})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := hiddenexec.CommandContext(ctx, path, args...).CombinedOutput()
	require.Error(t, err)
	assert.NotContains(t, string(out), "ran\n")
}
