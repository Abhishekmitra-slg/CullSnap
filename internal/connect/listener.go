package connect

import (
	"bufio"
	"context"
	"crypto/subtle"
	"cullsnap/internal/agent/toolserver"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/logger"
	"cullsnap/internal/safely"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	socketName = "connect.sock"
	// addressName is the file in the connections' folder that says where the
	// socket is; `cullsnap` reads it.
	addressName = "address"

	helloTimeout = 5 * time.Second
	maxOpen      = 8
	maxPerID     = 4
	// maxPending bounds the connections whose greeting is still being read.
	maxPending = 8
	// After maxRefusals wrong greetings within refusalWindow, wrong ones are
	// told to wait. Good ones still get in: 32 random bytes can't be guessed, and
	// one program that goes on trying must not lock out the others.
	maxRefusals   = 10
	refusalWindow = time.Minute
)

// sameHash compares two hashes in a time that says nothing about them.
func sameHash(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

type member struct {
	id     string
	cancel context.CancelFunc
}

// listener is the open socket. It exists only while a connection is on.
type listener struct {
	manager *Manager
	ln      net.Listener
	path    string
	tempDir string // removed with the socket; empty when it lies in the runtime folder

	ctx    context.Context
	cancel context.CancelFunc
	now    func() time.Time

	mu       sync.Mutex
	conns    map[net.Conn]bool // every open one; true once greeted
	members  map[net.Conn]member
	pending  int
	refusals []time.Time
	stopped  bool
}

// openListener opens the socket. m.mu is held.
func openListener(m *Manager) (*listener, error) {
	l := &listener{
		manager: m, now: time.Now,
		conns: map[net.Conn]bool{}, members: map[net.Conn]member{},
	}
	dir := filepath.Join(m.runtimeDir, "run")
	path := filepath.Join(dir, socketName)
	address := filepath.Join(m.dir, addressName)
	// Whoever calls holds the lock, so a socket that is there is a leftover.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Log.Debug("connect: an old socket stays", slog.Any("error", err))
	}
	ln, err := toolserver.ListenPrivate(dir, socketName)
	if err != nil {
		logger.Log.Info("connect: using a temporary folder for the socket", slog.Any("reason", err))
		if l.tempDir, err = os.MkdirTemp("", "cullsnap-"); err != nil {
			return nil, fmt.Errorf("failed to create a folder for the socket: %w", err)
		}
		path = filepath.Join(l.tempDir, socketName)
		if ln, err = toolserver.ListenPrivate(l.tempDir, socketName); err != nil {
			_ = os.Remove(l.tempDir)
			return nil, fmt.Errorf("failed to open the socket: %w", err)
		}
	}
	l.ln, l.path = ln, path
	l.ctx, l.cancel = context.WithCancel(context.Background())
	err = os.MkdirAll(m.dir, 0o700)
	if err == nil {
		// Written beside and renamed, so that nobody reads half of it.
		if err = os.WriteFile(address+".new", []byte(path), 0o600); err == nil {
			err = os.Rename(address+".new", address)
		}
	}
	if err != nil {
		_ = l.stop()
		return nil, fmt.Errorf("failed to write the socket's address: %w", err)
	}
	logger.Log.Debug("connect: listening", slog.String("path", path))
	l.manager.wg.Add(1)
	go l.accept()
	return l, nil
}

// stop closes the socket and every connection without waiting; Manager.Close
// waits for what still runs.
func (l *listener) stop() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return nil
	}
	l.stopped = true
	l.cancel()
	var errs []error
	// Closing a Unix listener also removes its file.
	if err := l.ln.Close(); err != nil {
		errs = append(errs, fmt.Errorf("failed to close the socket: %w", err))
	}
	for conn := range l.conns {
		_ = conn.Close()
	}
	if err := os.Remove(filepath.Join(l.manager.dir, addressName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, fmt.Errorf("failed to remove the socket's address: %w", err))
	}
	if l.tempDir != "" {
		if err := os.Remove(l.tempDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("failed to remove the socket's folder: %w", err))
		}
	}
	return errors.Join(errs...)
}

// join counts a greeted connection in, unless too many are open.
func (l *listener) join(conn net.Conn, id string, cancel context.CancelFunc) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	same := 0
	for _, other := range l.members {
		if other.id == id {
			same++
		}
	}
	if l.stopped || len(l.members) >= maxOpen || same >= maxPerID {
		return false
	}
	l.members[conn] = member{id: id, cancel: cancel}
	l.conns[conn] = true
	return true
}

// cut ends every open connection of one id, and the calls that run on them.
func (l *listener) cut(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for conn, m := range l.members {
		if m.id == id {
			m.cancel()
			_ = conn.Close()
		}
	}
}

func (l *listener) accept() {
	defer l.manager.wg.Done()
	var wait time.Duration
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			if l.ctx.Err() != nil {
				return
			}
			// A moment's shortage, of files say, must not end the listening. One
			// that lasts is logged once and tried ever more rarely.
			if wait == 0 {
				logger.Log.Warn("connect: the socket failed", slog.Any("error", err))
			}
			wait = min(max(2*wait, 100*time.Millisecond), time.Minute)
			select {
			case <-time.After(wait):
				continue
			case <-l.ctx.Done():
				return
			}
		}
		wait = 0
		if !l.track(conn) {
			refuse(conn, pipe.CodeBusy, "too many connections are open")
			_ = conn.Close()
			continue
		}
		l.manager.wg.Add(1)
		go l.serve(conn)
	}
}

func (l *listener) track(conn net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped || l.pending >= maxPending {
		return false
	}
	l.pending++
	l.conns[conn] = false
	return true
}

// blocked reports whether too many wrong greetings came lately. l.mu is held.
func (l *listener) blocked() bool {
	since := l.now().Add(-refusalWindow)
	for len(l.refusals) > 0 && l.refusals[0].Before(since) {
		l.refusals = l.refusals[1:]
	}
	return len(l.refusals) >= maxRefusals
}

// refused counts a wrong greeting, and reports whether there had been too many
// before it.
func (l *listener) refused() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.blocked() {
		return true
	}
	l.refusals = append(l.refusals, l.now())
	if len(l.refusals) == maxRefusals {
		logger.Log.Warn("connect: too many wrong greetings")
	}
	return false
}

func (l *listener) serve(conn net.Conn) {
	defer l.manager.wg.Done()
	ctx, cancel := context.WithCancel(l.ctx)
	defer cancel()
	defer func() {
		_ = conn.Close()
		l.mu.Lock()
		delete(l.conns, conn)
		delete(l.members, conn)
		l.mu.Unlock()
	}()

	hello, code, silent := l.greet(conn)
	l.mu.Lock()
	l.pending--
	l.mu.Unlock()
	switch {
	// It tried nothing, so nothing is counted.
	case silent:
		refuse(conn, pipe.CodeBusy, "no greeting arrived")
		return
	case code == "":
		code = l.manager.admit(l, conn, &hello, cancel)
	}
	switch code {
	case "":
	case pipe.CodeUnknown:
		if l.refused() {
			refuse(conn, pipe.CodeBusy, "too many wrong tries, wait a minute")
			return
		}
		refuse(conn, code, "CullSnap does not know this connection; add it again in Settings")
		return
	case pipe.CodePaused:
		refuse(conn, code, "this connection is paused in CullSnap")
		return
	case pipe.CodeConsent:
		refuse(conn, code, "agree to this connection again in CullSnap's Settings")
		return
	case pipe.CodeVersion:
		refuse(conn, code, "this cullsnap does not match the app; install it again in Settings")
		return
	default:
		refuse(conn, code, "too many connections are open")
		return
	}
	if _, err := io.WriteString(conn, pipe.Accepted); err != nil {
		logger.Log.Debug("connect: the program left before the answer", slog.Any("error", err))
		return
	}
	hello.Secret = ""
	if err := safely.Do("connection "+hello.Connection, func() error {
		l.manager.handler(ctx, conn, hello)
		return nil
	}); err != nil {
		logger.Log.Error("connect: a connection failed", slog.Any("error", err))
	}
}

// refuse answers before the connection is closed. A program that has sent nothing
// must get this line: on Windows it can miss the closing itself, and would then
// wait for ever.
func refuse(conn net.Conn, code, sentence string) {
	if err := conn.SetWriteDeadline(time.Now().Add(helloTimeout)); err != nil {
		return
	}
	if _, err := io.WriteString(conn, "no "+code+" "+sentence+"\n"); err != nil {
		logger.Log.Debug("connect: the refused program left", slog.Any("error", err))
	}
}

// greet reads the greeting. code says what is wrong with it; silent is true when
// nothing arrived at all. Nothing of the greeting is
// logged: it holds the secret.
func (l *listener) greet(conn net.Conn) (hello pipe.Hello, code string, silent bool) {
	if err := conn.SetReadDeadline(time.Now().Add(helloTimeout)); err != nil {
		return hello, pipe.CodeUnknown, false
	}
	// The socket's folder keeps others out; this holds should its rights change.
	if err := samePeer(conn); err != nil {
		logger.Log.Warn("connect: refused a program of another user", slog.Any("error", err))
		return hello, pipe.CodeUnknown, false
	}
	reader := bufio.NewReaderSize(conn, pipe.MaxHello)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		// Nothing at all, whether it closed or only waited, is no try.
		return hello, pipe.CodeUnknown, len(line) == 0
	}
	// The program waits for the answer, so nothing may follow the greeting.
	if reader.Buffered() != 0 {
		return hello, pipe.CodeUnknown, false
	}
	if err := json.Unmarshal(line, &hello); err != nil {
		return hello, pipe.CodeUnknown, false
	}
	// The version first: a newer program may know modes that this app does not.
	if hello.V != pipe.Version {
		return hello, pipe.CodeVersion, false
	}
	if hello.Mode != pipe.ModeMCP && hello.Mode != pipe.ModeCLI {
		return hello, pipe.CodeUnknown, false
	}
	if conn.SetReadDeadline(time.Time{}) != nil {
		return hello, pipe.CodeUnknown, false
	}
	return hello, "", false
}
