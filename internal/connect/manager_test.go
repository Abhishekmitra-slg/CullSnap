package connect

import (
	"bufio"
	"context"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/logger"
	"cullsnap/internal/storage"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	logger.Log = slog.New(slog.DiscardHandler)
	os.Exit(m.Run())
}

type fixture struct {
	t       *testing.T
	store   *storage.SQLiteStore
	config  string
	runtime string
	manager *Manager
	served  chan pipe.Hello
	ended   chan struct{}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	// A short folder: a socket's path has little room, and test names are long.
	short, err := os.MkdirTemp("", "cs")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	store, err := storage.NewSQLiteStore(filepath.Join(short, "db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	f := &fixture{
		t: t, store: store, config: filepath.Join(short, "c"), runtime: filepath.Join(short, "r"),
		served: make(chan pipe.Hello, 32), ended: make(chan struct{}, 32),
	}
	f.manager = f.open()
	return f
}

// open starts a manager that echoes what a connection sends until it ends.
func (f *fixture) open() *Manager {
	f.t.Helper()
	m, err := New(Config{
		Store: f.store, ConfigDir: f.config, RuntimeDir: f.runtime,
		Handler: func(ctx context.Context, conn io.ReadWriteCloser, hello pipe.Hello) {
			f.served <- hello
			_, _ = io.Copy(conn, conn)
			f.ended <- struct{}{}
		},
	})
	require.NoError(f.t, err)
	f.t.Cleanup(func() { require.NoError(f.t, m.Close()) })
	return m
}

func (f *fixture) address() string {
	data, err := os.ReadFile(filepath.Join(f.config, "connections", addressName))
	require.NoError(f.t, err)
	return string(data)
}

func (f *fixture) secret(id string) string {
	data, err := os.ReadFile(filepath.Join(f.config, "connections", id+".secret"))
	require.NoError(f.t, err)
	return string(data)
}

// send connects, writes a line and returns the connection with the answer.
func (f *fixture) send(line string) (net.Conn, string) {
	f.t.Helper()
	conn, err := net.Dial("unix", f.address())
	require.NoError(f.t, err)
	f.t.Cleanup(func() { _ = conn.Close() })
	require.NoError(f.t, conn.SetDeadline(time.Now().Add(20*time.Second)))
	_, err = io.WriteString(conn, line)
	require.NoError(f.t, err)
	answer, err := bufio.NewReader(conn).ReadString('\n')
	require.NoError(f.t, err)
	return conn, answer
}

func (f *fixture) greet(id, secret string) (net.Conn, string) {
	line, err := json.Marshal(pipe.Hello{V: pipe.Version, Connection: id, Secret: secret, Mode: pipe.ModeCLI, Args: []string{"photos", "list"}})
	require.NoError(f.t, err)
	return f.send(string(line) + "\n")
}

// closed reports whether the other side has closed the connection, and not only
// said nothing until the deadline.
func closed(conn net.Conn) bool {
	_, err := conn.Read(make([]byte, 1))
	return err != nil && !errors.Is(err, os.ErrDeadlineExceeded)
}

func TestNothingListensUntilAConnectionIsOn(t *testing.T) {
	f := newFixture(t)
	address := filepath.Join(f.config, "connections", addressName)
	assert.NoFileExists(t, address)

	c, err := f.manager.Create("  Nightly\u202e script\n", "script", 1)
	require.NoError(t, err)
	assert.Equal(t, "Nightly script", c.Name)
	assert.Regexp(t, idPattern, c.ID)
	secret := f.secret(c.ID)
	assert.Len(t, secret, 64)
	assert.Equal(t, hashOf(secret), c.SecretSHA256)
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(f.config, "connections", c.ID+".secret"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	socket := f.address()

	require.NoError(t, f.manager.Pause(c.ID))
	assert.NoFileExists(t, address)
	assert.NoFileExists(t, socket)
	require.NoError(t, f.manager.Resume(c.ID))
	assert.FileExists(t, address)
	require.NoError(t, f.manager.Remove(c.ID))
	assert.NoFileExists(t, address)
	assert.NoFileExists(t, filepath.Join(f.config, "connections", c.ID+".secret"))
	assert.Empty(t, f.manager.List())
}

func TestCreateRefuses(t *testing.T) {
	f := newFixture(t)
	for name, args := range map[string]struct {
		name, program string
		consent       int
	}{
		"no name":         {" \n ", "script", 1},
		"unknown program": {"x", "word", 1},
		"no consent":      {"x", "script", 0},
	} {
		_, err := f.manager.Create(args.name, args.program, args.consent)
		assert.Error(t, err, name)
	}
	long, err := f.manager.Create(strings.Repeat("é", 100), "script", 1)
	require.NoError(t, err)
	assert.Equal(t, maxName, len([]rune(long.Name)))
	for _, id := range []string{"", "../../x", "caaaaaa"} {
		assert.ErrorIs(t, f.manager.Remove(id), ErrNoConnection, id)
		assert.ErrorIs(t, f.manager.Pause(id), ErrNoConnection, id)
	}
}

func TestOnlyTheRightSecretGetsIn(t *testing.T) {
	f := newFixture(t)
	c, err := f.manager.Create("a", "script", 1)
	require.NoError(t, err)
	other, err := f.manager.Create("b", "script", 1)
	require.NoError(t, err)
	secret := f.secret(c.ID)

	conn, answer := f.greet(c.ID, secret)
	require.Equal(t, pipe.Accepted, answer)
	hello := <-f.served
	assert.Equal(t, c.ID, hello.Connection)
	assert.Equal(t, []string{"photos", "list"}, hello.Args)
	assert.Empty(t, hello.Secret)
	require.NoError(t, conn.Close())
	<-f.ended

	// A wrong secret, the secret of another connection and an unknown id read the same.
	var answers []string
	for _, try := range [][2]string{{c.ID, "wrong"}, {c.ID, f.secret(other.ID)}, {"caaaaaa", secret}, {c.ID, c.SecretSHA256}} {
		_, answer := f.greet(try[0], try[1])
		answers = append(answers, answer)
	}
	for _, answer := range answers {
		assert.Equal(t, answers[0], answer)
		assert.Contains(t, answer, "no "+pipe.CodeUnknown)
	}
	_, answer = f.send("not json\n")
	assert.Contains(t, answer, "no "+pipe.CodeUnknown)
	_, answer = f.send(`{"v":2,"connection":"` + c.ID + `","mode":"cli"}` + "\n")
	assert.Contains(t, answer, "no "+pipe.CodeVersion)

	// A removed connection's secret opens nothing any more.
	require.NoError(t, f.manager.Remove(c.ID))
	_, answer = f.greet(c.ID, secret)
	assert.Contains(t, answer, "no "+pipe.CodeUnknown)
}

func TestTooManyWrongTries(t *testing.T) {
	f := newFixture(t)
	c, err := f.manager.Create("a", "script", 1)
	require.NoError(t, err)
	for range maxRefusals {
		f.greet(c.ID, "wrong")
	}
	_, answer := f.greet(c.ID, f.secret(c.ID))
	assert.Contains(t, answer, "no "+pipe.CodeBusy, "even the right one waits")

	f.manager.mu.Lock()
	l := f.manager.ln
	f.manager.mu.Unlock()
	l.mu.Lock()
	l.now = func() time.Time { return time.Now().Add(2 * refusalWindow) }
	l.mu.Unlock()
	_, answer = f.greet(c.ID, f.secret(c.ID))
	assert.Equal(t, pipe.Accepted, answer)
}

func TestPauseCutsAndLimitsHold(t *testing.T) {
	f := newFixture(t)
	var ids []string
	for _, name := range []string{"a", "b", "c"} {
		c, err := f.manager.Create(name, "script", 1)
		require.NoError(t, err)
		ids = append(ids, c.ID)
	}
	var conns []net.Conn
	open := func(id string) string {
		conn, answer := f.greet(id, f.secret(id))
		conns = append(conns, conn)
		return answer
	}
	for range maxPerID {
		require.Equal(t, pipe.Accepted, open(ids[0]))
	}
	assert.Contains(t, open(ids[0]), "no "+pipe.CodeBusy, "per connection")
	for range maxOpen - maxPerID {
		require.Equal(t, pipe.Accepted, open(ids[1]))
	}
	assert.Contains(t, open(ids[2]), "no "+pipe.CodeBusy, "all together")

	require.NoError(t, f.manager.Pause(ids[0]))
	for range maxPerID {
		<-f.ended
	}
	assert.True(t, closed(conns[0]))
	_, answer := f.greet(ids[0], f.secret(ids[0]))
	assert.Contains(t, answer, "no "+pipe.CodePaused)
	// The others go on.
	other := conns[maxPerID+1]
	_, err := io.WriteString(other, "still")
	require.NoError(t, err)
	back := make([]byte, 5)
	_, err = io.ReadFull(other, back)
	require.NoError(t, err)
	assert.Equal(t, "still", string(back))

	require.NoError(t, f.manager.Close())
	for range maxOpen - maxPerID {
		<-f.ended
	}
}

// A second CullSnap on the same data changes nothing: a pause made there would
// be stored and shown while the first went on serving the program.
func TestASecondCullSnapStaysOut(t *testing.T) {
	f := newFixture(t)
	c, err := f.manager.Create("a", "script", 1)
	require.NoError(t, err)
	address, secret := f.address(), f.secret(c.ID)

	second := f.open()
	assert.True(t, second.ElsewhereOpen())
	assert.Equal(t, address, f.address(), "the address still leads to the first")
	assert.ErrorIs(t, second.Pause(c.ID), ErrElsewhere)
	assert.ErrorIs(t, second.Resume(c.ID), ErrElsewhere)
	assert.ErrorIs(t, second.Remove(c.ID), ErrElsewhere)
	_, err = second.Create("b", "script", 1)
	assert.ErrorIs(t, err, ErrElsewhere)
	assert.Equal(t, secret, f.secret(c.ID))
	_, answer := f.greet(c.ID, secret)
	assert.Equal(t, pipe.Accepted, answer)

	later, err := f.manager.Create("b", "script", 1)
	require.NoError(t, err)
	assert.Len(t, second.List(), 2, "the second shows what the first did since")

	// Once the first is gone, the second takes over, with what is stored.
	require.NoError(t, f.manager.Close())
	require.NoError(t, second.Pause(later.ID))
	assert.False(t, second.ElsewhereOpen())
	_, answer = f.greet(c.ID, secret)
	assert.Equal(t, pipe.Accepted, answer, "and listens for the ones that are on")
}

func TestCloseWaitsForAHandlerOfAListenerThatStopped(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	ended := make(chan struct{})
	// This one takes the place of the fixture's.
	require.NoError(t, f.manager.Close())
	m, err := New(Config{
		Store: f.store, ConfigDir: f.config, RuntimeDir: f.runtime,
		Handler: func(ctx context.Context, _ io.ReadWriteCloser, _ pipe.Hello) {
			<-ctx.Done()
			<-release
			close(ended)
		},
	})
	require.NoError(t, err)
	f.manager = m
	c, err := m.Create("a", "script", 1)
	require.NoError(t, err)
	_, answer := f.greet(c.ID, f.secret(c.ID))
	require.Equal(t, pipe.Accepted, answer)
	// Pausing the only connection stops the listener while its handler runs on.
	require.NoError(t, m.Pause(c.ID))

	closing := make(chan error)
	go func() { closing <- m.Close() }()
	select {
	case <-closing:
		t.Fatal("Close did not wait for the handler")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-closing)
	<-ended
}

type failingStore struct{ Store }

func (failingStore) RemoveConnection(string) error { return errors.New("disk full") }

func TestARemoveThatCannotBeStoredKeepsTheConnectionOut(t *testing.T) {
	f := newFixture(t)
	c, err := f.manager.Create("a", "script", 1)
	require.NoError(t, err)
	_, err = f.manager.Create("b", "script", 1)
	require.NoError(t, err)
	secret := f.secret(c.ID)
	f.manager.store = failingStore{f.store}

	assert.ErrorContains(t, f.manager.Remove(c.ID), "disk full")
	all := f.manager.List()
	require.Len(t, all, 2, "the person still sees it")
	_, answer := f.greet(c.ID, secret)
	assert.Contains(t, answer, "no "+pipe.CodePaused)

	require.NoError(t, f.manager.Close())
	after := f.open()
	_, answer = f.greet(c.ID, secret)
	assert.Contains(t, answer, "no "+pipe.CodePaused, "also after a restart")
	require.NoError(t, after.Remove(c.ID))
	assert.Len(t, after.List(), 1)
}
