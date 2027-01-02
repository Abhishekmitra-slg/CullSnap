package app

import (
	"cmp"
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent/toolserver"
	"cullsnap/internal/connect"
	"cullsnap/internal/connect/cli"
	"cullsnap/internal/connect/install"
	"cullsnap/internal/connect/pipe"
	"cullsnap/internal/connection"
	"cullsnap/internal/logger"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	connectionShutdown = 5 * time.Second
	endOldRunsEvery    = time.Minute
)

// programState is what App keeps of the person's own programs.
type programState struct {
	mu      sync.Mutex
	manager *connect.Manager // nil while connections are off
	scopes  *connect.Scopes

	// Set by tests, in place of the system's folder dialog.
	chooseFolder func() (string, error)

	// Set by tests.
	now   func() time.Time
	every time.Duration // how often old runs are ended
}

// startConnections lets the person's own programs reach the app. The screens
// for it do not exist yet, so only a switch turns it on. The app works without
// it, so a failure is only logged.
func (a *App) startConnections() {
	if os.Getenv(pipe.Switch) != "1" {
		return
	}
	a.programs.mu.Lock()
	defer a.programs.mu.Unlock()
	// Startup runs again when the web view reloads.
	if a.programs.manager != nil {
		return
	}
	layout, err := a.layout()
	if err != nil {
		return // logged there
	}
	list, err := actions.Default(agentLibrary{a})
	if err != nil {
		logger.Log.Warn("app: connections are off", slog.Any("error", err))
		return
	}

	// The socket listens before New returns, so a program can be here before
	// there is anything to serve it with.
	ready := make(chan struct{})
	var (
		manager *connect.Manager
		scopes  *connect.Scopes
	)
	manager, err = connect.New(connect.Config{
		Store: a.store, ConfigDir: layout.Config, RuntimeDir: layout.Runtime,
		Handler: func(ctx context.Context, conn io.ReadWriteCloser, hello pipe.Hello) {
			select {
			case <-ready:
			case <-ctx.Done():
				return
			}
			a.serveProgram(ctx, list, scopes, conn, &hello)
		},
	})
	if err != nil {
		logger.Log.Warn("app: connections are off", slog.Any("error", err))
		return
	}
	scopes = connect.NewScopes(connect.ScopesConfig{
		Store: a.store, Review: a.review,
		Connection: func(id string) (connection.Connection, bool) { return manager.Connection(id) },
		Used:       manager.Used,
		Shown:      reviewWindow{a}.ShownFolder,
		Recent:     a.store.GetRecents,
		Now:        a.programs.now,
	})
	close(ready)
	a.programs.manager, a.programs.scopes = manager, scopes
	// `cullsnap open` on Windows has no other way to find the app.
	if executable, err := os.Executable(); err == nil {
		if err := pipe.NoteApp(layout.Config, executable); err != nil {
			logger.Log.Debug("app: `cullsnap open` will not find the app", slog.Any("error", err))
		}
	}
	// An installed command follows the version of the app.
	a.runInBackground("update of the cullsnap command", func(context.Context) {
		command, err := install.New(filepath.Join(layout.Config, pipe.Folder, "install.json"))
		if err == nil {
			err = command.Refresh()
		}
		if err != nil {
			logger.Log.Debug("app: the cullsnap command was not updated", slog.Any("error", err))
		}
	}, nil)

	every := cmp.Or(a.programs.every, endOldRunsEvery)
	a.runInBackground("end of old connection runs", func(ctx context.Context) {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				scopes.EndOld()
			}
		}
	}, nil)
}

// serveProgram answers one connection until it or the app ends.
func (a *App) serveProgram(ctx context.Context, list *actions.List, scopes *connect.Scopes, conn io.ReadWriteCloser, hello *pipe.Hello) {
	scope, err := scopes.For(hello.Connection)
	if err != nil {
		logger.Log.Debug("app: a connection is not served", slog.Any("error", err))
		return
	}
	if hello.Mode == pipe.ModeCLI {
		cli.Serve(ctx, conn, hello, list, scope)
		return
	}
	server, err := toolserver.NewServer(ctx, list, scope, a.Version)
	if err != nil {
		logger.Log.Warn("app: failed to offer the tools to a connection", slog.Any("error", err))
		return
	}
	server.Handle(ctx, conn)
}

// closeConnections ends what programs are doing, before the database closes.
func (a *App) closeConnections(ctx context.Context) {
	a.programs.mu.Lock()
	defer a.programs.mu.Unlock()
	if a.programs.manager == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, connectionShutdown)
	defer cancel()
	if err := a.programs.manager.Close(ctx); err != nil {
		logger.Log.Warn("app: failed to end the connections", slog.Any("error", err))
	}
	a.programs.scopes.Close(ctx)
}
