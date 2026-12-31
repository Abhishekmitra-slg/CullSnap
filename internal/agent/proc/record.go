package proc

import (
	"cullsnap/internal/logger"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v3/process"
)

const (
	// recordDir is the folder below the runtime folder that holds the records.
	recordDir    = "run"
	recordPrefix = "agent-"
	recordSuffix = ".json"

	// startTimeTolerance allows for the rounding of process start times, in milliseconds.
	startTimeTolerance = 2000
)

// processID names one process for good. The system gives the number of a process
// that ended to a new one, so the number alone could be any other program.
type processID struct {
	PID       int32 `json:"pid"`
	StartedAt int64 `json:"startedAt"` // milliseconds since 1970
}

// programRecord notes on disk which agent program belongs to which running CullSnap.
type programRecord struct {
	Program processID `json:"program"`
	Owner   processID `json:"owner"`
	Path    string    `json:"path"`
}

func identify(pid int) (processID, error) {
	p, err := process.NewProcess(int32(pid))
	if err != nil {
		return processID{}, fmt.Errorf("failed to find process %d: %w", pid, err)
	}
	startedAt, err := p.CreateTime()
	if err != nil {
		return processID{}, fmt.Errorf("failed to read start time of process %d: %w", pid, err)
	}
	return processID{PID: int32(pid), StartedAt: startedAt}, nil
}

// isRunning reports whether this very process still runs.
func (id processID) isRunning() bool {
	now, err := identify(int(id.PID))
	if err != nil {
		return false
	}
	difference := now.StartedAt - id.StartedAt
	return -startTimeTolerance <= difference && difference <= startTimeTolerance
}

// descendants lists the children of pid, their children and so on.
func descendants(pid int) []processID {
	all, err := process.Processes()
	if err != nil {
		logger.Log.Warn("agent: failed to list processes", slog.Any("error", err))
		return nil
	}
	children := make(map[int32][]*process.Process)
	for _, p := range all {
		// A process that ended since it was listed has no parent to report.
		if parent, err := p.Ppid(); err == nil {
			children[parent] = append(children[parent], p)
		}
	}
	var found []processID
	seen := map[int32]bool{int32(pid): true}
	for queue := []int32{int32(pid)}; len(queue) > 0; queue = queue[1:] {
		for _, child := range children[queue[0]] {
			if seen[child.Pid] {
				continue
			}
			seen[child.Pid] = true
			queue = append(queue, child.Pid)
			if startedAt, err := child.CreateTime(); err == nil {
				found = append(found, processID{PID: child.Pid, StartedAt: startedAt})
			}
		}
	}
	return found
}

// endProcesses kills those of the processes that still run.
func endProcesses(ids []processID) {
	self := int32(os.Getpid())
	for _, id := range ids {
		if id.PID == self || id.PID <= 1 {
			continue
		}
		// Opened before the check, because where the system allows it, this holds
		// on to the process: its number can't reach another one afterwards.
		p, err := os.FindProcess(int(id.PID))
		if err != nil {
			continue
		}
		if id.isRunning() {
			if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				logger.Log.Warn("agent: failed to end a process", slog.Int("pid", int(id.PID)), slog.Any("error", err))
			}
		}
		_ = p.Release()
	}
}

// record notes a running program and returns a function that removes the note.
func record(runtimeDir string, pid int, path string) (remove func(), err error) {
	program, err := identify(pid)
	if err != nil {
		return nil, err
	}
	owner, err := identify(os.Getpid())
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(programRecord{Program: program, Owner: owner, Path: path})
	if err != nil {
		return nil, fmt.Errorf("failed to encode the program's record: %w", err)
	}
	dir := filepath.Join(runtimeDir, recordDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create the folder for records: %w", err)
	}
	file := filepath.Join(dir, recordPrefix+strconv.Itoa(pid)+recordSuffix)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return nil, fmt.Errorf("failed to write the program's record: %w", err)
	}
	return func() { removeRecord(file) }, nil
}

// StopLeftovers ends the agent programs of a CullSnap that no longer runs, with
// what they started. Those of another CullSnap that is still open are left alone.
func StopLeftovers(runtimeDir string) error {
	dir := filepath.Join(runtimeDir, recordDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to look for records of agent programs: %w", err)
	}
	var errs []error
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), recordPrefix) && strings.HasSuffix(entry.Name(), recordSuffix) {
			errs = append(errs, stopIfLeftover(filepath.Join(dir, entry.Name())))
		}
	}
	return errors.Join(errs...)
}

func stopIfLeftover(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("failed to read a program's record: %w", err)
	}
	var note programRecord
	if err := json.Unmarshal(data, &note); err != nil {
		// Cut off by a crash. It does not say which process to stop.
		logger.Log.Warn("agent: removing an unreadable record", slog.String("path", file), slog.Any("error", err))
		removeRecord(file)
		return nil
	}
	if note.Owner.isRunning() {
		return nil
	}
	if note.Program.isRunning() {
		logger.Log.Info("agent: stopping a program left over from an earlier session",
			slog.Int("pid", int(note.Program.PID)), slog.String("path", note.Path))
		endProcesses(append(descendants(int(note.Program.PID)), note.Program))
	}
	removeRecord(file)
	return nil
}

func removeRecord(file string) {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Log.Warn("agent: failed to remove a program's record", slog.String("path", file), slog.Any("error", err))
	}
}
