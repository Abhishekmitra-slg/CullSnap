// Package acp runs agents that speak the Agent Client Protocol. It is the only
// code that knows the protocol's library.
//
// An agent is another company's program and everything it says is untrusted.
// What it may do is decided elsewhere: its own tools are switched off by the
// launch, CullSnap's tools go through the gate, and here every request for
// anything else is refused and a tool that ran anyway ends the conversation.
package acp

import (
	"context"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/bridge"
	"cullsnap/internal/agent/lock"
	"cullsnap/internal/agent/proc"
	"cullsnap/internal/logger"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	sdk "github.com/coder/acp-go-sdk"
)

// authRequired is the protocol's code for "sign in first".
const authRequired = -32000

// Runner starts agents over the Agent Client Protocol.
type Runner struct {
	// Version is CullSnap's, told to the agent.
	Version string
}

var _ agent.Runner = Runner{}

// Start starts the agent's program and a session in it, with CullSnap's tools.
func (r Runner) Start(ctx context.Context, launch agent.Launch, tools agent.Tools, sink agent.Sink) (agent.Conversation, error) {
	stderr := &ring{}
	path, args, err := locked(launch, tools)
	if err != nil {
		return nil, &agent.EndedError{Reason: launch.Name + " could not be locked in, so it was not started", Err: err}
	}
	process, err := proc.Start(proc.Spec{
		Path: path, Args: args, Dir: launch.WorkDir, Env: launch.Env,
		Stderr: stderr, RuntimeDir: launch.RuntimeDir,
	})
	if err != nil {
		return nil, &agent.EndedError{Reason: launch.Name + " could not be started", Err: err}
	}
	c := newConversation(launch, process, stderr, sink)
	if err := c.open(ctx, r.Version, tools); err != nil {
		// A conversation that had already ended, by the tripwire for one, says
		// why better than the step that then failed.
		over := c.Err()
		c.end("closed", nil)
		<-c.done
		if over != nil {
			return nil, over
		}
		return nil, c.startError(ctx, err)
	}
	logger.Log.Debug("agent: conversation started", slog.String("agent", launch.Name))
	return c, nil
}

// locked returns what to start: the program itself, or the system's lock
// around it, which also lets it start CullSnap for the tools.
func locked(launch agent.Launch, tools agent.Tools) (path string, args []string, err error) {
	if launch.Lock == nil {
		return launch.Path, launch.Args, nil
	}
	rules := *launch.Lock
	rules.Read = append(slices.Clone(rules.Read), tools.Server.Command)
	for _, variable := range tools.Server.Env {
		if variable.Name == bridge.SocketEnv && filepath.IsAbs(variable.Value) {
			rules.SocketDir = filepath.Dir(variable.Value)
		}
	}
	return lock.Command(rules, launch.Path, launch.Args)
}

// startError turns what went wrong into what the person is told.
func (c *conversation) startError(ctx context.Context, err error) error {
	var signIn *agent.SignInError
	var ended *agent.EndedError
	switch {
	case errors.As(err, &signIn), errors.As(err, &ended):
		return err
	case errors.Is(ctx.Err(), context.Canceled):
		return ctx.Err()
	}
	logger.Log.Warn("agent: failed to start", slog.String("agent", c.launch.Name), slog.Any("error", err),
		slog.Any("output", c.stderr.tail()))
	if errors.Is(err, context.DeadlineExceeded) {
		return &agent.EndedError{Reason: c.launch.Name + " did not answer in time", Err: err}
	}
	return &agent.EndedError{Reason: c.launch.Name + " could not be started", Err: err}
}

// open leads the agent from its start to a session that is ready.
func (c *conversation) open(ctx context.Context, version string, tools agent.Tools) error {
	limit := agent.StartTimeout
	if c.launch.FirstStart {
		limit = agent.FirstStartTimeout
	}
	step, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	// No file, terminal or elicitation capability: an agent gets CullSnap's
	// tools and nothing else.
	hello, err := c.conn.Initialize(step, sdk.InitializeRequest{
		ProtocolVersion: sdk.ProtocolVersionNumber,
		ClientInfo:      &sdk.Implementation{Name: "cullsnap", Version: version},
	})
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if hello.ProtocolVersion != sdk.ProtocolVersionNumber {
		return &agent.EndedError{Reason: fmt.Sprintf("This version of %s speaks a newer protocol than CullSnap", c.launch.Name)}
	}
	methods := c.allowedMethods(hello.AuthMethods)
	c.methods = methods

	if chosen := c.launch.AuthMethod; chosen != "" {
		// Checked again here, so that an id from the window alone can't start
		// another way to sign in.
		if !slices.ContainsFunc(methods, func(m agent.AuthMethod) bool { return m.ID == chosen }) {
			return &agent.EndedError{Reason: "CullSnap does not offer this way to sign in"}
		}
		signing, done := context.WithTimeout(ctx, agent.SignInTimeout)
		defer done()
		if _, err := c.conn.Authenticate(signing, sdk.AuthenticateRequest{MethodId: sdk.AuthMethodId(chosen)}); err != nil {
			return &agent.EndedError{Reason: "Signing in did not work", Err: err}
		}
		// The sign-in took its own time.
		step, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}

	env := make([]sdk.EnvVariable, 0, len(tools.Server.Env))
	for _, variable := range tools.Server.Env {
		env = append(env, sdk.EnvVariable{Name: variable.Name, Value: variable.Value})
	}
	meta, err := sdk.NewMeta(c.launch.SessionMeta)
	if err != nil {
		return fmt.Errorf("the settings of the session: %w", err)
	}
	session, err := c.conn.NewSession(step, sdk.NewSessionRequest{
		Meta: meta,
		Cwd:  c.launch.WorkDir,
		McpServers: []sdk.McpServer{{Stdio: &sdk.McpServerStdio{
			Name: tools.Server.Name, Command: tools.Server.Command, Args: tools.Server.Args, Env: env,
		}}},
	})
	if err != nil {
		var request *sdk.RequestError
		if errors.As(err, &request) && request.Code == authRequired {
			return &agent.SignInError{Methods: methods}
		}
		return fmt.Errorf("new session: %w", err)
	}
	// Without an id no update would ever be handled, and the tripwire would
	// see none.
	if session.SessionId == "" {
		return errors.New("new session: the agent named none")
	}
	c.begin(session.SessionId)
	c.takeOptions(session.ConfigOptions)

	if err := c.setMode(step, session); err != nil {
		return &agent.EndedError{Reason: c.launch.Name + " would not switch to asking for permission", Err: err}
	}
	if c.launch.Model != "" {
		if err := c.SetModel(step, c.launch.Model); err != nil {
			// The model may be gone; the agent's own default does.
			logger.Log.Warn("agent: the chosen model is not offered", slog.Any("error", err))
		}
	}
	return c.awaitTools(ctx, tools.Asked)
}

// allowedMethods keeps the ways to sign in that the catalog lists. An agent that
// has no list, one the person added by command, offers what it offers.
func (c *conversation) allowedMethods(offered []sdk.AuthMethod) []agent.AuthMethod {
	var methods []agent.AuthMethod
	for _, method := range offered {
		if method.Agent == nil {
			continue
		}
		id := string(method.Agent.Id)
		if c.launch.Recognise != agent.RecogniseNothing && !slices.Contains(c.launch.AuthMethods, id) {
			continue
		}
		m := agent.AuthMethod{ID: id, Name: line(method.Agent.Name)}
		if method.Agent.Description != nil {
			m.Description = line(*method.Agent.Description)
		}
		methods = append(methods, m)
	}
	return methods
}

// setMode sets the mode of the lockdown. An agent that refuses gets no session.
func (c *conversation) setMode(ctx context.Context, session sdk.NewSessionResponse) error {
	mode := c.launch.Mode
	if mode == "" {
		return nil
	}
	for _, option := range session.ConfigOptions {
		if s := option.Select; s != nil && s.Category != nil && *s.Category == sdk.SessionConfigOptionCategoryMode {
			_, err := c.conn.SetSessionConfigOption(ctx, sdk.SetSessionConfigOptionRequest{
				ValueId: &sdk.SetSessionConfigOptionValueId{
					SessionId: c.sessionID(), ConfigId: s.Id, Value: sdk.SessionConfigValueId(mode),
				},
			})
			return err
		}
	}
	_, err := c.conn.SetSessionMode(ctx, sdk.SetSessionModeRequest{SessionId: c.sessionID(), ModeId: sdk.SessionModeId(mode)})
	return err
}

// awaitTools makes sure that the agent took CullSnap's tools. Without this, one
// that left them out would look like an agent that knows nothing.
func (c *conversation) awaitTools(ctx context.Context, asked <-chan struct{}) error {
	timer := time.NewTimer(agent.ToolsTimeout)
	defer timer.Stop()
	select {
	case <-asked:
		return nil
	case <-c.process.Done():
		return errors.New("the program ended")
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return &agent.EndedError{Reason: c.launch.Name + " did not connect to CullSnap's tools"}
	}
}

// image makes the protocol's block of a picture.
func image(block agent.Block) sdk.ContentBlock {
	return sdk.ImageBlock(base64.StdEncoding.EncodeToString(block.Image), block.MIMEType)
}
