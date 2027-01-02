package connect

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/connection"
	"cullsnap/internal/imports"
	"cullsnap/internal/logger"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Store is what the manager needs of the database.
type Store interface {
	AddConnection(c *connection.Connection) error
	Connections() ([]connection.Connection, error)
	SetConnectionEnabled(id string, enabled bool) error
	SetConnectionFolders(id, folders string) error
	TouchConnection(id string, at time.Time) error
	RemoveConnection(id string) error
}

// Handler serves one greeted connection. It returns when the connection ends or
// ctx is cancelled, which pausing and removing do; the manager closes the
// connection afterwards. The greeting holds no secret any more.
type Handler func(ctx context.Context, conn io.ReadWriteCloser, hello pipe.Hello)

// Programs are the values of a connection's program.
func Programs() []string {
	return []string{"claude-code", "codex", "gemini", "copilot", "claude-desktop", "cursor", "vscode", "script"}
}

// ConsentVersion is the version of the text a person agrees to when they let a
// program in. A connection that agreed to another one waits until they agree
// again. Raise it when the text changes in what it says.
const ConsentVersion = 1

// maxName bounds the name of a connection, in runes.
const maxName = 60

// ErrNoConnection is returned for a connection that does not exist.
var ErrNoConnection = errors.New("there is no such connection")

var errClosing = errors.New("CullSnap is closing")

// Config is what a Manager works with.
type Config struct {
	Store      Store
	ConfigDir  string // secrets and the socket's address lie below it
	RuntimeDir string // the socket lies below it
	Handler    Handler
}

// ErrElsewhere is returned by a second CullSnap on the same data: only one of
// them may listen and change connections.
var ErrElsewhere = errors.New("another CullSnap window has this open")

// lockName is the file whose lock makes one CullSnap the owner of the
// connections.
const lockName = "lock"

// Manager keeps the connections and listens while at least one is on. Every
// change of a connection goes through the one Manager that holds the lock, so
// that what it holds is what is true: a pause made beside it would change the
// database and leave the program connected.
type Manager struct {
	store      Store
	dir        string // <config>/connections
	runtimeDir string
	handler    Handler

	mu      sync.Mutex
	entries map[string]connection.Connection
	ln      *listener // nil while nothing is on
	closed  bool
	unlock  func() // nil while another CullSnap is the owner

	// wg counts the goroutines of every listener there has been: a listener that
	// was stopped can still have a handler that is ending.
	wg sync.WaitGroup
}

// New reads the connections and starts listening if one of them is on.
func New(cfg Config) (*Manager, error) {
	m := &Manager{
		store: cfg.Store, dir: filepath.Join(cfg.ConfigDir, pipe.Folder), runtimeDir: cfg.RuntimeDir,
		handler: cfg.Handler, entries: map[string]connection.Connection{},
	}
	// Before the lock, which would make the folder readable to others.
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to make the folder of the connections: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch err := m.own(); {
	case errors.Is(err, ErrElsewhere):
		logger.Log.Info("connect: another CullSnap has the connections")
	case err != nil:
		return nil, err
	default:
		if err := m.listen(); err != nil {
			// The app works without it, and Settings says why nothing can connect.
			logger.Log.Warn("connect: not listening", slog.Any("error", err))
		}
	}
	return m, nil
}

// own makes this Manager the owner, if it is not yet and no other is, and then
// reads what the one before left. m.mu is held.
func (m *Manager) own() error {
	if m.closed {
		return errClosing
	}
	if m.unlock != nil {
		return nil
	}
	unlock, err := imports.LockFile(filepath.Join(m.dir, lockName))
	if errors.Is(err, imports.ErrBusy) {
		return ErrElsewhere
	}
	if err != nil {
		return fmt.Errorf("failed to lock the connections: %w", err)
	}
	if err := m.read(); err != nil {
		unlock()
		return err
	}
	// Left by a CullSnap that crashed; nobody else can be listening now.
	if err := os.Remove(filepath.Join(m.dir, pipe.AddressFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Log.Debug("connect: an old address stays", slog.Any("error", err))
	}
	m.unlock = unlock
	return nil
}

// read takes the connections from the database. m.mu is held.
func (m *Manager) read() error {
	all, err := m.store.Connections()
	if err != nil {
		return fmt.Errorf("failed to read the connections: %w", err)
	}
	m.entries = make(map[string]connection.Connection, len(all))
	for i := range all {
		m.entries[all[i].ID] = all[i]
	}
	return nil
}

// List returns the connections, the oldest first.
func (m *Manager) List() []connection.Connection {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Beside the owner, what was read before may be old.
	if m.unlock == nil && !m.closed {
		if err := m.read(); err != nil {
			logger.Log.Warn("connect: showing what was read before", slog.Any("error", err))
		}
	}
	all := make([]connection.Connection, 0, len(m.entries))
	for id := range m.entries {
		all = append(all, m.entries[id])
	}
	slices.SortFunc(all, func(a, b connection.Connection) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return all
}

// Connection returns one connection as it is now.
func (m *Manager) Connection(id string) (connection.Connection, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[id]
	return c, ok
}

// Used notes that a connection was just used.
func (m *Manager) Used(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[id]
	if !ok {
		return
	}
	c.LastUsed = at
	m.entries[id] = c
	if err := m.store.TouchConnection(id, at); err != nil {
		logger.Log.Warn("connect: the last use was not stored", slog.String("connection", id), slog.Any("error", err))
	}
}

// ElsewhereOpen reports whether another CullSnap has the connections, so that
// nothing can connect to this one and nothing can be changed here.
func (m *Manager) ElsewhereOpen() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	// The other one may have closed since.
	if m.unlock == nil && !m.closed {
		if err := m.own(); err != nil {
			return errors.Is(err, ErrElsewhere)
		}
		if err := m.listen(); err != nil {
			logger.Log.Warn("connect: not listening", slog.Any("error", err))
		}
	}
	return false
}

// Create lets a new program in. The secret it returns nowhere: it is written to
// a file that only this user can read, where `cullsnap` finds it.
func (m *Manager) Create(name, program string, consent int) (connection.Connection, error) {
	var none connection.Connection
	name = cleanName(name)
	switch {
	case name == "":
		return none, errors.New("the connection needs a name")
	case !slices.Contains(Programs(), program):
		return none, errors.New("unknown program")
	case consent != ConsentVersion:
		return none, errors.New("the person has not agreed to the current text")
	}
	random := make([]byte, 36)
	if _, err := rand.Read(random); err != nil {
		return none, fmt.Errorf("failed to make the connection's secret: %w", err)
	}
	id := "c" + strings.ToLower(base32.StdEncoding.EncodeToString(random[:4]))[:6]
	secret := hex.EncodeToString(random[4:])
	c := connection.Connection{
		ID: id, Name: name, Program: program, SecretSHA256: hashOf(secret), Enabled: true,
		Folders: connection.FolderShown, ConsentVersion: consent,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.own(); err != nil {
		return none, err
	}
	if _, taken := m.entries[id]; taken {
		return none, errors.New("failed to make a new id, try again")
	}
	if err := m.writeSecret(id, secret); err != nil {
		return none, err
	}
	if err := m.store.AddConnection(&c); err != nil {
		_ = os.Remove(m.secretPath(id))
		return none, fmt.Errorf("failed to store the connection: %w", err)
	}
	m.entries[id] = c
	if err := m.listen(); err != nil {
		logger.Log.Warn("connect: not listening", slog.Any("error", err))
	}
	logger.Log.Info("connect: a program was added", slog.String("connection", id), slog.String("program", program))
	return c, nil
}

// Pause cuts the connection's calls at once and refuses new ones.
func (m *Manager) Pause(id string) error { return m.setEnabled(id, false) }

// Resume lets a paused connection in again.
func (m *Manager) Resume(id string) error { return m.setEnabled(id, true) }

// SetFolders changes which folders a connection may work on: folders is
// connection.FolderShown, connection.FoldersOpened or a JSON list that the
// person picked. The next call goes by it.
func (m *Manager) SetFolders(id, folders string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.own(); err != nil {
		return err
	}
	c, ok := m.entries[id]
	if !ok {
		return ErrNoConnection
	}
	if err := m.store.SetConnectionFolders(id, folders); err != nil {
		return fmt.Errorf("failed to store that: %w", err)
	}
	c.Folders = folders
	m.entries[id] = c
	return nil
}

func (m *Manager) setEnabled(id string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.own(); err != nil {
		return err
	}
	c, ok := m.entries[id]
	if !ok {
		return ErrNoConnection
	}
	// Cut first: a database that cannot be written must not keep a program in.
	c.Enabled = enabled
	m.entries[id] = c
	if !enabled && m.ln != nil {
		m.ln.cut(id)
	}
	storeErr := m.store.SetConnectionEnabled(id, enabled)
	listenErr := m.listen()
	if storeErr != nil {
		return fmt.Errorf("failed to store that: %w", storeErr)
	}
	return listenErr
}

// Remove takes a connection away: its calls end, and its secret and permissions
// are deleted.
func (m *Manager) Remove(id string) error {
	if !pipe.ValidID(id) {
		return ErrNoConnection
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.own(); err != nil {
		return err
	}
	if _, ok := m.entries[id]; !ok {
		return ErrNoConnection
	}
	if m.ln != nil {
		m.ln.cut(id)
	}
	var errs []error
	// The secret goes first: whatever fails after it, the file that lets a
	// program in is gone.
	if err := os.Remove(m.secretPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, fmt.Errorf("failed to delete the secret: %w", err))
	}
	if err := m.store.RemoveConnection(id); err != nil {
		// It stays listed, paused, so that the person sees it and can try again.
		// Forgotten here, it would be back and on after the next start.
		c := m.entries[id]
		c.Enabled = false
		m.entries[id] = c
		errs = append(errs, err)
		if err := m.store.SetConnectionEnabled(id, false); err != nil {
			errs = append(errs, err)
		}
	} else {
		delete(m.entries, id)
	}
	if err := m.listen(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Close ends every connection and waits for their handlers, until ctx ends: one
// that hangs on a drive that does not answer must not keep CullSnap from
// quitting. The lock is then kept until the process ends, as something may still
// be served.
func (m *Manager) Close(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	ln := m.ln
	m.ln = nil
	m.mu.Unlock()
	var err error
	if ln != nil {
		err = ln.stop()
	}
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return errors.Join(err, fmt.Errorf("a connection did not end: %w", ctx.Err()))
	}
	// Only now: nothing of this one is served any more.
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unlock != nil {
		m.unlock()
		m.unlock = nil
	}
	return err
}

// listen starts or stops the listener so that it runs exactly while a connection
// is on. m.mu is held.
func (m *Manager) listen() error {
	wanted := false
	for id := range m.entries {
		wanted = wanted || m.entries[id].Enabled
	}
	switch {
	case m.closed:
		return nil
	case !wanted:
		if m.ln == nil {
			return nil
		}
		ln := m.ln
		m.ln = nil
		// Without waiting: a handler that is ending may need m.mu.
		return ln.stop()
	case m.ln != nil:
		return nil
	}
	ln, err := openListener(m)
	if err != nil {
		return err
	}
	m.ln = ln
	return nil
}

// admit checks a greeting and, where it is good, counts the connection in, in one
// step, so that a pause can't fall between the two.
func (m *Manager) admit(l *listener, conn net.Conn, hello *pipe.Hello, cancel context.CancelFunc) (code string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[hello.Connection]
	// Compared also for an id nobody has, so that the time says nothing.
	if !sameHash(hashOf(hello.Secret), c.SecretSHA256) || !ok {
		return pipe.CodeUnknown
	}
	switch {
	case !c.Enabled:
		return pipe.CodePaused
	case c.ConsentVersion != ConsentVersion:
		return pipe.CodeConsent
	case m.closed || m.ln != l || !l.join(conn, c.ID, cancel):
		return pipe.CodeBusy
	}
	now := time.Now().UTC()
	if now.Sub(c.LastUsed) >= time.Minute {
		c.LastUsed = now.Truncate(time.Second)
		m.entries[c.ID] = c
		if err := m.store.TouchConnection(c.ID, c.LastUsed); err != nil {
			logger.Log.Warn("connect: failed to note the use", slog.Any("error", err))
		}
	}
	return ""
}

func (m *Manager) secretPath(id string) string { return filepath.Join(m.dir, pipe.SecretFile(id)) }

func (m *Manager) writeSecret(id, secret string) error {
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return fmt.Errorf("failed to make the folder of the secrets: %w", err)
	}
	file, err := os.OpenFile(m.secretPath(id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("failed to create the secret's file: %w", err)
	}
	_, writeErr := file.WriteString(secret)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(m.secretPath(id))
		return fmt.Errorf("failed to write the secret: %w", err)
	}
	return nil
}

// hashOf is enough for a secret of 32 random bytes: there is nothing to guess,
// so a slow hash would add nothing.
func hashOf(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// cleanName drops what would break a line or hide text, and cuts the rest.
func cleanName(name string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || (unicode.IsSpace(r) && r != ' ') {
			continue
		}
		if n == maxName {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}
