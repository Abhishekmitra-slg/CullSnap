// Package proc starts an agent's program and ends it together with everything it
// started. Agents are other people's programs that run tools of their own, so
// ending only the process CullSnap started would leave the rest running.
//
// On Windows the program runs in a job object, which the system ends even if
// CullSnap crashes. Elsewhere it gets a process group of its own, and a record
// on disk lets the next start of CullSnap end what a crash left behind.
package proc

import (
	"cullsnap/internal/logger"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// waitDelay bounds the wait for the error output, which a child of the program
// that escaped could hold open forever.
const waitDelay = 2 * time.Second

// Spec describes a program to start.
type Spec struct {
	// Path is the absolute path of the program. It is never looked up or given
	// to a shell. On Windows a .cmd or .bat file runs through cmd.exe, and then
	// Path and Args may only hold harmless characters.
	Path string
	Args []string
	// Dir is the absolute working folder.
	Dir string
	// Env is the whole environment, built with Environment.
	Env []string
	// Stderr receives the error output. Its Write calls must return at once.
	Stderr io.Writer
	// RuntimeDir is CullSnap's runtime folder, where the record of the running
	// program is kept.
	RuntimeDir string
}

// Process is a running program and everything it starts.
type Process struct {
	// Stdin and Stdout are the program's standard input and output.
	Stdin  io.WriteCloser
	Stdout io.ReadCloser

	cmd  *exec.Cmd
	tree tree
	done chan struct{}
	err  error // written before done is closed

	stopOnce     sync.Once
	removeRecord func()
}

// Start starts the program. The caller must end it with Stop, also after it
// ended by itself.
func Start(spec Spec) (*Process, error) {
	if !filepath.IsAbs(spec.Path) {
		return nil, fmt.Errorf("program path %q is not absolute", spec.Path)
	}
	if !filepath.IsAbs(spec.Dir) {
		return nil, fmt.Errorf("working folder %q is not absolute", spec.Dir)
	}
	cmd, err := command(spec.Path, spec.Args)
	if err != nil {
		return nil, err
	}
	cmd.Dir = spec.Dir
	// Never nil, which would hand CullSnap's own environment to the program.
	cmd.Env = append([]string{}, spec.Env...)
	cmd.Stderr = spec.Stderr
	cmd.WaitDelay = waitDelay

	// Own pipes, so that waiting for the program does not close them while the
	// last of its output is still being read.
	inRead, inWrite, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create the program's input: %w", err)
	}
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		_ = inRead.Close()
		_ = inWrite.Close()
		return nil, fmt.Errorf("failed to create the program's output: %w", err)
	}
	cmd.Stdin, cmd.Stdout = inRead, outWrite

	tree, err := startTree(cmd)
	// The program holds its own copies of these ends.
	_ = inRead.Close()
	_ = outWrite.Close()
	if err != nil {
		_ = inWrite.Close()
		_ = outRead.Close()
		return nil, fmt.Errorf("failed to start %s: %w", filepath.Base(spec.Path), err)
	}

	p := &Process{
		Stdin:  inWrite,
		Stdout: outRead,
		cmd:    cmd,
		tree:   tree,
		done:   make(chan struct{}),
	}
	if spec.RuntimeDir != "" {
		p.removeRecord, err = record(spec.RuntimeDir, cmd.Process.Pid, spec.Path)
		if err != nil {
			// Only the clean-up after a crash needs the record.
			logger.Log.Warn("agent: failed to record the program", slog.Any("error", err))
		}
	}
	logger.Log.Debug("agent: program started", slog.String("path", spec.Path), slog.Int("pid", cmd.Process.Pid))
	go p.wait()
	return p, nil
}

func (p *Process) wait() {
	err := p.cmd.Wait()
	// What the program left running has nobody to talk to any more.
	p.tree.kill()
	p.err = err
	logger.Log.Debug("agent: program ended", slog.Int("pid", p.cmd.Process.Pid), slog.Any("result", err))
	close(p.done)
}

func (p *Process) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// PID is the process number of the program.
func (p *Process) PID() int { return p.cmd.Process.Pid }

// Done is closed when the program has ended.
func (p *Process) Done() <-chan struct{} { return p.done }

// Err says how the program ended. It is only set once Done is closed.
func (p *Process) Err() error {
	select {
	case <-p.done:
		return p.err
	default:
		return nil
	}
}

// Stop closes the program's input, gives it grace to end by itself, and then ends
// it and everything it started. It can be called more than once and from several
// goroutines; every call returns after all has ended.
func (p *Process) Stop(grace time.Duration) error {
	var err error
	p.stopOnce.Do(func() { err = p.stop(grace) })
	return err
}

func (p *Process) stop(grace time.Duration) error {
	// Listed while the program still runs: a child that left its process group
	// can only be found through its parent. So outside Windows, such a child of a
	// program that crashed is not ended.
	var children []processID
	if !p.exited() {
		children = p.tree.children()
	}
	// In the background, because on Windows closing waits for a Write that is
	// still blocked, which only ending the program releases. The error is of no
	// use: the program may have closed the pipe already by ending.
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		_ = p.Stdin.Close()
	}()

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-p.done:
	case <-timer.C:
	}
	p.tree.end(children, p.exited())
	<-p.done
	p.tree.release()
	<-closed

	err := p.Stdout.Close()
	if p.removeRecord != nil {
		p.removeRecord()
	}
	if err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("failed to close the program's output: %w", err)
	}
	return nil
}
