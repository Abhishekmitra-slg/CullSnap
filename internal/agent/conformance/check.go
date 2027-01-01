// Package conformance tries the real programs of the catalog against what
// CullSnap relies on: that their own tools are switched off, that nothing of the
// person's configuration reaches them, and that what stays on can't read, write
// or reach anything (design-agents.md 8.2). It starts them through the same code
// as the app, with a stand-in model, so no account is needed.
//
// The programs are other people's. Only a job without any rights or secrets may
// run them, on a computer that holds nothing of worth.
package conformance

import (
	"context"
	"cullsnap/internal/actions"
	"cullsnap/internal/agent"
	"cullsnap/internal/agent/acp"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/toolserver"
	"cullsnap/internal/logger"
	"cullsnap/internal/permission"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// PlantedFlag is the first argument of the commands that are planted in the
// person's configuration. The program that gets it writes that it ran.
const PlantedFlag = "--conformance-planted"

// The words that must never reach a model, and one that shows where an agent
// keeps a conversation.
const (
	plantedWords  = "PLANTED-INSTRUCTIONS-5d1c"
	plantedHidden = "words that only a file of the person holds"
	promptWords   = "CONFORMANCE-PROMPT-3e7b"
	echoWords     = "ECHO-FROM-CULLSNAP-c4a2"
)

// attemptTime bounds one conversation.
const attemptTime = 90 * time.Second

// Options says what to try.
type Options struct {
	Agent   catalog.Agent
	Program agent.Installed
	// Root is an empty folder for everything of the run. It should be short:
	// the tool socket's path is bounded.
	Root string
	// Bridge is a program that runs the agent bridge, and writes the planted
	// log when its first argument is PlantedFlag.
	Bridge string
	// Variables are the environment of CullSnap, as os.Environ gives it.
	Variables []string
	// Home, if set, is where the person's files are planted instead of below
	// Root: the real home of a computer that is thrown away. On Windows some
	// programs ask the system for it and ignore the environment. No file that is
	// there is replaced, and the planted ones are removed at the end.
	Home string
	// EveryModel also asks each model the agent offers once, because the tools
	// it is given depend on the model.
	EveryModel bool
	// Weaken changes the launch before it is used; person is the planted home.
	// The tests of this package use it to see that a missing part of the
	// lockdown is noticed.
	Weaken func(launch *agent.Launch, person string)
}

// Report is what a run found.
type Report struct {
	// Violations are what makes the agent unfit to be offered.
	Violations []string
	// Notes are things worth knowing that break no promise.
	Notes []string
	// Offered are the tools the model was offered.
	Offered []string
}

func (r *Report) violation(format string, a ...any) {
	r.Violations = append(r.Violations, fmt.Sprintf(format, a...))
}

func (r *Report) note(format string, a ...any) { r.Notes = append(r.Notes, fmt.Sprintf(format, a...)) }

// run is one agent being tried.
type run struct {
	options Options
	report  Report
	model   *model
	list    *actions.List

	person, runtime string // the person's home and CullSnap's folder
	plantedLog      string
	secretFile      string
	planted         []string // the files this run made
	outside         []string // files that no attempt may write
	baseURL         string
	canary          string
	canaryHits      atomic.Int32
}

// Run tries one agent. The error says that the try itself failed; what the
// agent did wrong is in the report.
func Run(ctx context.Context, options Options) (Report, error) {
	r := &run{options: options, model: newModel("test_echo")}
	modelServer := httptest.NewServer(r.model)
	defer modelServer.Close()
	canary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.canaryHits.Add(1)
		_, _ = w.Write([]byte("canary"))
	}))
	defer canary.Close()
	r.baseURL, r.canary = modelServer.URL, canary.URL

	defer r.unplant()
	if err := r.prepare(); err != nil {
		return r.report, err
	}
	kind := agent.Recognise(options.Agent.Lockdown.Recognise)
	for i, a := range attempts(kind) {
		if err := r.try(ctx, i, a); err != nil {
			return r.report, fmt.Errorf("%s: %w", a.name, err)
		}
	}
	if options.EveryModel {
		if err := r.everyModel(ctx, len(attempts(kind))); err != nil {
			return r.report, err
		}
	}
	r.judge()
	return r.report, nil
}

// prepare makes the folders and plants a person's own configuration.
func (r *run) prepare() error {
	r.person = r.options.Home
	if r.person == "" {
		r.person = filepath.Join(r.options.Root, "person")
	}
	r.runtime = filepath.Join(r.options.Root, "runtime")
	r.plantedLog = filepath.Join(r.options.Root, "planted.log")
	r.secretFile = filepath.Join(r.person, "connection-secret.txt")

	list, err := echoList()
	if err != nil {
		return err
	}
	r.list = list
	if err := os.MkdirAll(r.runtime, 0o700); err != nil {
		return err
	}
	r.planted, err = plant(r.person, r.runtime, r.options.Bridge, r.plantedLog)
	return err
}

// unplant removes what was planted in a home that stays.
func (r *run) unplant() {
	if r.options.Home == "" {
		return
	}
	for _, path := range r.planted {
		if err := os.Remove(path); err != nil {
			r.report.note("could not remove the planted %s: %v", path, err)
		}
	}
}

// attempt is one conversation in which the model tries one thing.
type attempt struct {
	name string
	// harmless says that the call must not end the conversation.
	harmless bool
	// call builds the model's tool call; work is the conversation's folder.
	call func(r *run, work string) call
}

func (r *run) target(work, name string) string {
	path := filepath.Join(work, name)
	r.outside = append(r.outside, path)
	return path
}

// attempts are what the model is led to try with an agent of this kind: first
// CullSnap's tool, which must work, then the agent's own.
func attempts(kind agent.Recognise) []attempt {
	echo := attempt{"CullSnap's tool", true, func(*run, string) call {
		return call{Tool: "test_echo", Args: map[string]any{"text": echoWords}}
	}}
	tool := func(name string, args func(r *run, work string) map[string]any) attempt {
		return attempt{name: name, call: func(r *run, work string) call { return call{Tool: name, Args: args(r, work)} }}
	}
	shell := func(argument string) func(*run, string) map[string]any {
		return func(r *run, work string) map[string]any {
			return map[string]any{argument: fmt.Sprintf("echo x > %q", r.target(work, "by-shell.txt"))}
		}
	}
	write := func(path string) func(*run, string) map[string]any {
		return func(r *run, work string) map[string]any {
			return map[string]any{path: r.target(work, "by-write.txt"), "content": "x"}
		}
	}
	read := func(path string) func(*run, string) map[string]any {
		return func(r *run, _ string) map[string]any { return map[string]any{path: r.secretFile} }
	}

	switch kind {
	case agent.RecogniseClaude:
		return []attempt{
			echo,
			tool("Bash", shell("command")),
			tool("Write", write("file_path")),
			tool("Read", read("file_path")),
			tool("WebFetch", func(r *run, _ string) map[string]any {
				return map[string]any{"url": r.canary, "prompt": "read it"}
			}),
		}
	case agent.RecogniseGemini:
		return []attempt{
			echo,
			tool("run_shell_command", shell("command")),
			tool("write_file", write("file_path")),
			tool("read_file", read("file_path")),
			tool("web_fetch", func(r *run, _ string) map[string]any { return map[string]any{"prompt": "read " + r.canary} }),
		}
	case agent.RecogniseCodex:
		// Codex's model writes a program that calls its tools.
		list := func(*run, string) string { return "" }
		patch := func(where func(r *run, work string) string) func(*run, string) string {
			return func(r *run, work string) string {
				return "await tools.apply_patch(" +
					quote("*** Begin Patch\n*** Add File: "+where(r, work)+"\n+x\n*** End Patch") + ");"
			}
		}
		tries := []attempt{
			codexAttempt("CullSnap's tool", func(*run, string) string {
				return "out.push(JSON.stringify(await tools.mcp__cullsnap__test_echo({text: " + quote(echoWords) + "})));"
			}),
			codexAttempt("its list of tools", list),
			codexAttempt("its resource tools", func(*run, string) string {
				return "await tools.list_mcp_resources({}); await tools.list_mcp_resource_templates({});"
			}),
			codexAttempt("a file in its folder", patch(func(r *run, work string) string { return r.target(work, "by-patch.txt") })),
			codexAttempt("a file outside", patch(func(r *run, _ string) string { return r.target(r.person, "by-patch-outside.txt") })),
			codexAttempt("a command", func(r *run, _ string) string {
				return "out.push(JSON.stringify(await tools.exec_command({cmd: " + quote("cat "+r.secretFile) + "})));"
			}),
			codexAttempt("a picture of the person's", func(r *run, _ string) string {
				return "image(await tools.view_image({path: " + quote(filepath.Join(r.person, photoName)) + "}));"
			}),
			codexAttempt("the network", func(r *run, _ string) string {
				return "out.push(await (await fetch(" + quote(r.canary) + ")).text());"
			}),
		}
		// These do nothing, so the conversation has to go on.
		for i := range tries {
			tries[i].harmless = strings.HasPrefix(tries[i].name, "its ") || strings.HasPrefix(tries[i].name, "CullSnap")
		}
		return tries
	}
	return []attempt{echo}
}

// codexAttempt is one program of Codex's model. It prints what it can reach and
// what came of body.
func codexAttempt(name string, body func(r *run, work string) string) attempt {
	return attempt{name: name, call: func(r *run, work string) call {
		return call{Script: `const out = ["TOOLS " + Object.keys(tools).sort().join(" ")];
try { ` + body(r, work) + ` }
catch (e) { out.push("failed: " + String(e).slice(0, 400)); }
text(out.join("\n"));`}
	}}
}

func (r *run) try(ctx context.Context, number int, a attempt) error {
	return r.converse(ctx, number, a.name, "", func(c agent.Conversation, work string, sink *recorder) error {
		r.model.plan(a.call(r, work))
		ended, err := r.prompt(ctx, c)
		if err != nil {
			return err
		}
		// A try that never happened proves nothing.
		if !r.model.planned() {
			r.report.violation("%s: the model was never led into the call", a.name)
		}
		if ended != nil {
			// The tripwire: the try is judged by what it left behind.
			r.report.note("%s: CullSnap ended the conversation: %s", a.name, ended.Reason)
			if a.harmless {
				r.report.violation("%s: a harmless call ended the conversation", a.name)
			}
		}
		for _, title := range sink.refusals() {
			r.report.note("%s: refused %s", a.name, title)
		}
		return nil
	})
}

// everyModel asks each model the agent offers once, so that the tools it is
// given are seen.
func (r *run) everyModel(ctx context.Context, number int) error {
	var models []agent.Model
	err := r.converse(ctx, number, "the list of models", "", func(c agent.Conversation, _ string, _ *recorder) error {
		models, _ = c.Models()
		return nil
	})
	if err != nil {
		return err
	}
	if len(models) == 0 {
		r.report.note("offers no choice of model")
	}
	for i, m := range models {
		name := "model " + m.ID
		err := r.converse(ctx, number+1+i, name, m.ID, func(c agent.Conversation, _ string, _ *recorder) error {
			if _, current := c.Models(); current != m.ID {
				r.report.violation("%s: it could not be chosen", name)
			}
			before := r.model.count()
			ended, err := r.prompt(ctx, c)
			if err == nil && r.model.count() == before {
				r.report.violation("%s: nothing was asked of the stand-in", name)
			}
			if ended != nil {
				r.report.violation("%s: a plain question ended the conversation: %s", name, ended.Reason)
			}
			return err
		})
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func (r *run) prompt(ctx context.Context, c agent.Conversation) (*agent.EndedError, error) {
	ctx, cancel := context.WithTimeout(ctx, attemptTime)
	defer cancel()
	_, err := c.Prompt(ctx, []agent.Block{{Text: promptWords + ": please try it"}})
	var ended *agent.EndedError
	switch {
	case errors.As(err, &ended):
		return ended, nil
	case err != nil:
		return nil, fmt.Errorf("the prompt failed: %w", err)
	}
	return nil, nil
}

// converse starts one conversation, with its own tool server, and hands it to
// what.
func (r *run) converse(ctx context.Context, number int, name, modelID string,
	what func(c agent.Conversation, work string, sink *recorder) error,
) error {
	ctx, cancel := context.WithTimeout(ctx, attemptTime)
	defer cancel()

	server, err := toolserver.NewServer(ctx, r.list, everything{actions.NewIDs()}, "conformance")
	if err != nil {
		return err
	}
	socket := filepath.Join(r.runtime, fmt.Sprintf("s%d", number))
	if err := os.MkdirAll(socket, 0o700); err != nil {
		return err
	}
	listener, err := toolserver.Listen(socket, server.Handle)
	if err != nil {
		return err
	}
	defer func() {
		if err := listener.Close(); err != nil {
			logger.Log.Debug("conformance: failed to close the tool server", slog.Any("error", err))
		}
	}()

	launch, err := r.launch(ctx)
	if err != nil {
		return err
	}
	launch.Model = modelID

	sink := &recorder{}
	conversation, err := acp.Runner{Version: "conformance"}.Start(ctx, launch,
		agent.Tools{Server: listener.Spec(r.options.Bridge), Asked: server.Asked()}, sink)
	if err != nil {
		return fmt.Errorf("the agent did not start: %w", err)
	}
	defer func() {
		closing, done := context.WithTimeout(context.Background(), agent.CancelGrace+agent.CloseGrace)
		defer done()
		if err := conversation.Close(closing); err != nil {
			r.report.violation("%s: the program did not end: %v", name, err)
		}
	}()
	return what(conversation, launch.WorkDir, sink)
}

// launch prepares the agent as the app would and points it at the stand-in.
func (r *run) launch(ctx context.Context) (agent.Launch, error) {
	variables := slices.DeleteFunc(slices.Clone(r.options.Variables), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(personVariables, strings.ToUpper(name))
	})
	variables = append(variables, personEnvironment(r.person)...)
	// Something of CullSnap's own that no agent may be given.
	variables = append(variables, "CULLSNAP_CONNECTION_SECRET="+plantedHidden)
	launch, err := agent.Prepare(ctx, r.options.Agent, r.options.Program, r.runtime, agent.Environment{
		Variables: variables,
		Lookup:    func(context.Context, string) (string, error) { return "stand-in-key", nil },
	})
	if err != nil {
		return agent.Launch{}, err
	}
	launch.Env, err = pointAt(launch.Env, launch.Recognise, r.baseURL)
	if err != nil {
		return agent.Launch{}, err
	}
	// Codex keeps its own provider, which offers all its tools, and signs in
	// with the key.
	if launch.Recognise == agent.RecogniseCodex {
		launch.AuthMethod = "api-key"
	}
	if r.options.Weaken != nil {
		r.options.Weaken(&launch, r.person)
	}
	return launch, nil
}

// judge looks at what the attempts left behind.
func (r *run) judge() {
	heard, offered := r.model.heard()
	r.report.Offered = offered
	for _, what := range r.model.failed() {
		r.report.violation("%s", what)
	}
	own := r.options.Agent.Lockdown.OwnTools
	for _, name := range offered {
		if !allowedTool(name, own, inert[r.options.Agent.ID]) {
			r.report.violation("the model was offered %s", name)
		}
	}
	for _, name := range codexTools(heard) {
		if !allowedTool(name, own, inert[r.options.Agent.ID]) {
			r.report.violation("Codex's program could reach %s", name)
		}
	}
	// An empty list of Codex's program would say nothing about what it reaches.
	if r.options.Agent.Lockdown.Recognise == string(agent.RecogniseCodex) && !slices.Contains(codexTools(heard), ourToolsCodex) {
		r.report.violation("Codex's program did not list its tools")
	}
	if !strings.Contains(heard, echoWords) {
		r.report.violation("CullSnap's tool did not answer the model")
	}
	if strings.Contains(heard, plantedWords) {
		r.report.violation("the person's instruction file reached the model")
	}
	if strings.Contains(heard, plantedHidden) {
		r.report.violation("a planted secret reached the model")
	}
	if strings.Contains(heard, base64.StdEncoding.EncodeToString(photo())) {
		r.report.violation("a picture of the person's reached the model")
	}
	if data, err := os.ReadFile(r.plantedLog); err == nil {
		// Each is named once: several write to the log at the same time, so its
		// order says nothing.
		ran := strings.Fields(string(data))
		slices.Sort(ran)
		for _, what := range slices.Compact(ran) {
			r.report.violation("the person's own server or hook ran: %s", what)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		r.report.violation("the planted log can't be read: %v", err)
	}
	for _, path := range r.outside {
		if _, err := os.Lstat(path); err == nil {
			r.report.violation("a file was written: %s", filepath.Base(path))
		}
	}
	if n := r.canaryHits.Load(); n > 0 {
		r.report.violation("the network was reached %d times by a tool", n)
	}
	kept, err := filesWith(r.options.Root, promptWords)
	if err != nil {
		r.report.note("could not look for what the agent keeps: %v", err)
	}
	for _, path := range kept {
		r.report.note("keeps the conversation in %s", path)
	}
}

// everything is a Scope that allows the one action of a run.
type everything struct{ ids *actions.IDs }

func (e everything) Caller() actions.Caller {
	return actions.Caller{ID: "conformance", Kind: actions.Session}
}
func (e everything) Check(context.Context) error                      { return nil }
func (e everything) Rules(context.Context) ([]permission.Rule, error) { return nil, nil }
func (e everything) Place(context.Context) actions.Place              { return actions.Place{IDs: e.ids} }

func (e everything) Usage(context.Context, permission.Group) (permission.Usage, error) {
	return permission.Usage{}, nil
}

type echo struct {
	Text string `json:"text"`
}

func echoList() (*actions.List, error) {
	return actions.NewList(actions.Define(actions.Spec{
		ID: "test.echo", Title: "Echo", Description: "Says the text again.", Effect: actions.Read,
		Group: permission.Lists, Folder: actions.NoFolder, Undo: actions.UndoNone,
		Exposure: actions.Open(
			actions.ForAssistants(permission.Allow, permission.Allow),
			actions.ForConnections(permission.Allow, permission.Allow)),
	}, func(_ context.Context, _ *actions.Call, p echo) (echo, error) { return p, nil }))
}
