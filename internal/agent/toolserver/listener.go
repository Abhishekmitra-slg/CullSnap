// Package toolserver offers CullSnap's tools to a caller. A Listener takes the
// bridge processes agents start, on a socket that only this user can reach; it
// checks the secret and knows nothing else. A Server speaks the Model Context
// Protocol over any such connection, for one scope of the action list.
package toolserver

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"cullsnap/internal/agent/bridge"
	"cullsnap/internal/logger"
	"cullsnap/internal/reread"
	"cullsnap/internal/safely"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

const (
	socketDir = "run"
	// maxSocketPath is the longest socket path that is used. macOS takes 103
	// bytes, Linux and Windows 107.
	maxSocketPath = 100

	maxHello       = 4 << 10
	helloTimeout   = 5 * time.Second
	maxRefusals    = 10
	maxConnections = 4
	// maxPending bounds the connections whose handshake is still being read.
	maxPending = 8
)

// ErrTooManyRefusals ends a listener that was tried with wrong greetings too often.
var ErrTooManyRefusals = errors.New("too many connections with a wrong greeting")

// socketName matches the names Listen gives its sockets, so that clean-up removes
// nothing else.
var socketName = regexp.MustCompile(`^[0-9a-f]{8}\.sock$`)

// Handler serves one greeted connection. It returns when the connection ends or
// ctx is cancelled; the listener closes the connection afterwards.
type Handler func(ctx context.Context, conn io.ReadWriteCloser)

// EnvVar is one variable of the bridge's environment.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ServerSpec is what an agent is told about CullSnap's tool server, in the shape
// of the Agent Client Protocol's session/new.
type ServerSpec struct {
	// Name has no underscore, because Gemini's policy rules misread such names.
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Env     []EnvVar `json:"env"`
}

// Listener accepts the bridge processes of one caller.
type Listener struct {
	path    string
	secret  string
	tempDir string // removed on Close; empty when the socket is in the runtime folder
	handler Handler
	ln      net.Listener

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	pending  int
	served   int
	refusals int
	err      error
	closed   bool
}

// ListenLoopback is Listen for a program that a lock keeps from every socket of
// a file: it takes a port of this computer alone. Other users of the computer
// can reach the port, not get past the secret; ten wrong greetings of theirs end
// the conversation.
func ListenLoopback(handler Handler) (*Listener, error) {
	l, _, err := newListener(handler)
	if err != nil {
		return nil, err
	}
	var config net.ListenConfig
	if l.ln, err = config.Listen(context.Background(), "tcp4", "127.0.0.1:0"); err != nil {
		return nil, fmt.Errorf("failed to open a port for the tools: %w", err)
	}
	l.path = l.ln.Addr().String()
	l.start()
	return l, nil
}

// newListener returns a listener with a secret of its own and no socket yet, and
// the name a socket of it gets.
func newListener(handler Handler) (*Listener, string, error) {
	random := make([]byte, 36)
	if _, err := rand.Read(random); err != nil {
		return nil, "", fmt.Errorf("failed to make the socket's secret: %w", err)
	}
	return &Listener{
		secret:  hex.EncodeToString(random[4:]),
		handler: handler,
		conns:   make(map[net.Conn]struct{}),
	}, hex.EncodeToString(random[:4]) + ".sock", nil
}

func (l *Listener) start() {
	l.ctx, l.cancel = context.WithCancel(context.Background())
	logger.Log.Debug("agent: tool socket open", slog.String("path", l.path))
	l.wg.Add(1)
	go l.accept()
}

// Listen opens a new socket with a secret of its own below runtimeDir. Where that path is
// too long for a socket, or can't be used (a home on a network drive, say), a
// new private folder in the system's temporary folder takes its place.
func Listen(runtimeDir string, handler Handler) (*Listener, error) {
	l, name, err := newListener(handler)
	if err != nil {
		return nil, err
	}
	preferred := filepath.Join(runtimeDir, socketDir)
	ln, err := ListenPrivate(preferred, name)
	if err != nil {
		logger.Log.Info("agent: using a temporary folder for the tool socket", slog.Any("reason", err))
		l.tempDir, err = os.MkdirTemp("", "cullsnap-")
		if err != nil {
			return nil, fmt.Errorf("failed to create a folder for the tool socket: %w", err)
		}
		preferred = l.tempDir
		if ln, err = ListenPrivate(preferred, name); err != nil {
			_ = os.Remove(l.tempDir)
			return nil, fmt.Errorf("failed to open the tool socket: %w", err)
		}
	}
	l.ln = ln
	l.path = filepath.Join(preferred, name)
	l.start()
	return l, nil
}

// ListenPrivate opens a socket called name in dir, so that only this user can
// reach it: the folder is made, or checked to be the user's own and closed to
// others. It fails for a path that is too long for a socket.
func ListenPrivate(dir, name string) (net.Listener, error) {
	path := filepath.Join(dir, name)
	if len(path) > maxSocketPath {
		return nil, fmt.Errorf("socket path is %d bytes long, more than %d", len(path), maxSocketPath)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create %s: %w", dir, err)
	}
	if err := checkPrivate(dir); err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("failed to listen on %s: %w", path, err)
	}
	// The folder already keeps others out; this holds should its rights change.
	if err := restrictSocket(path); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// Spec tells an agent how to start a bridge to this listener. program is the
// path of CullSnap's own executable.
func (l *Listener) Spec(program string) ServerSpec {
	return ServerSpec{
		Name:    "cullsnap",
		Command: program,
		Args:    []string{bridge.Flag},
		Env: []EnvVar{
			{Name: bridge.SocketEnv, Value: l.path},
			{Name: bridge.SecretEnv, Value: l.secret},
		},
	}
}

// Done is closed when the listener stops, whether by Close or by itself.
func (l *Listener) Done() <-chan struct{} { return l.ctx.Done() }

// Err says why the listener stopped by itself. It is nil after a plain Close.
func (l *Listener) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// Close ends all connections, waits for their handlers and removes the socket.
// A handler must not call it.
func (l *Listener) Close() error {
	err := l.stop(nil)
	l.wg.Wait()
	if l.tempDir != "" {
		if rmErr := os.Remove(l.tempDir); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("failed to remove the socket's folder: %w", rmErr))
		}
	}
	return err
}

// stop closes the socket and the connections without waiting, so that it can be
// called by the goroutines that Close waits for.
func (l *Listener) stop(reason error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	l.err = reason
	l.cancel()
	// Closing a Unix listener also removes its file.
	err := l.ln.Close()
	for conn := range l.conns {
		_ = conn.Close()
	}
	if err != nil {
		return fmt.Errorf("failed to close the tool socket: %w", err)
	}
	return nil
}

func (l *Listener) accept() {
	defer l.wg.Done()
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			if l.ctx.Err() == nil {
				logger.Log.Warn("agent: tool socket failed", slog.Any("error", err))
				_ = l.stop(fmt.Errorf("tool socket failed: %w", err))
			}
			return
		}
		if !l.track(conn) {
			_ = conn.Close()
			continue
		}
		l.wg.Add(1)
		go l.serve(conn)
	}
}

func (l *Listener) track(conn net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.pending >= maxPending {
		return false
	}
	l.pending++
	l.conns[conn] = struct{}{}
	return true
}

func (l *Listener) serve(conn net.Conn) {
	defer l.wg.Done()
	defer func() {
		_ = conn.Close()
		l.mu.Lock()
		delete(l.conns, conn)
		l.mu.Unlock()
	}()

	greeted, silent := l.greet(conn)

	l.mu.Lock()
	l.pending--
	full := greeted && l.served >= maxConnections
	if greeted && !full {
		l.served++
	}
	// A connection that closed without a word tried nothing: clean-up does that
	// to see whether a socket is still in use.
	if !greeted && !silent && !l.closed {
		l.refusals++
	}
	tooMany := l.refusals >= maxRefusals
	l.mu.Unlock()

	switch {
	case tooMany:
		logger.Log.Warn("agent: closing the tool socket", slog.Any("reason", ErrTooManyRefusals))
		_ = l.stop(ErrTooManyRefusals)
		return
	case !greeted:
		logger.Log.Debug("agent: refused a connection to the tool socket")
		return
	case full:
		logger.Log.Warn("agent: refused a connection, too many are open", slog.Int("limit", maxConnections))
		return
	}
	defer func() {
		l.mu.Lock()
		l.served--
		l.mu.Unlock()
	}()

	if _, err := io.WriteString(conn, bridge.Accepted); err != nil {
		logger.Log.Debug("agent: the bridge left before the answer", slog.Any("error", err))
		return
	}
	if err := safely.Do("agent tool connection", func() error {
		l.handler(l.ctx, reread.Conn(conn))
		return nil
	}); err != nil {
		logger.Log.Error("agent: tool connection failed", slog.Any("error", err))
	}
}

// greet reads and checks the greeting. silent is true when nothing arrived before
// the other side closed. Nothing of the greeting is logged: it holds the secret.
func (l *Listener) greet(conn net.Conn) (ok, silent bool) {
	if err := conn.SetReadDeadline(time.Now().Add(helloTimeout)); err != nil {
		return false, false
	}
	reader := bufio.NewReaderSize(conn, maxHello)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return false, len(line) == 0 && errors.Is(err, io.EOF)
	}
	// The bridge waits for the answer, so nothing may follow the greeting.
	if reader.Buffered() != 0 {
		return false, false
	}
	var hello bridge.Hello
	if err := json.Unmarshal(line, &hello); err != nil || hello.V != bridge.Version {
		return false, false
	}
	if subtle.ConstantTimeCompare([]byte(hello.Secret), []byte(l.secret)) != 1 {
		return false, false
	}
	return conn.SetReadDeadline(time.Time{}) == nil, false
}

// RemoveLeftovers removes the sockets that a CullSnap which crashed left below
// runtimeDir. A socket that still answers belongs to another open CullSnap and stays.
func RemoveLeftovers(runtimeDir string) error {
	dir := filepath.Join(runtimeDir, socketDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to look for old tool sockets: %w", err)
	}
	var errs []error
	for _, entry := range entries {
		if !socketName.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
			_ = conn.Close()
			continue
		}
		logger.Log.Debug("agent: removing an old tool socket", slog.String("path", path))
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("failed to remove an old tool socket: %w", err))
		}
	}
	return errors.Join(errs...)
}
