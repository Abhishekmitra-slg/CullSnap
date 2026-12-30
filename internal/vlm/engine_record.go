package vlm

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
	engineRecordDir    = "run"
	engineRecordPrefix = "engine-"
	engineRecordSuffix = ".json"

	// startTimeTolerance allows for the rounding of process start times, in milliseconds.
	startTimeTolerance = 2000
)

// processID names one process for good. The system gives the number of a process
// that ended to a new one, so the number alone could be any other program.
type processID struct {
	PID       int32 `json:"pid"`
	StartedAt int64 `json:"startedAt"` // milliseconds since 1970
}

// engineRecord notes on disk which engine belongs to which running CullSnap. An
// engine outlives a CullSnap that crashed or was killed, and holds gigabytes of
// memory that only the next start of the app can free.
type engineRecord struct {
	Engine processID `json:"engine"`
	Owner  processID `json:"owner"`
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

// recordEngine notes a running engine in dir and returns a function that removes
// the note once the engine is gone.
func recordEngine(dir string, pid int) (remove func(), err error) {
	engine, err := identify(pid)
	if err != nil {
		return nil, err
	}
	owner, err := identify(os.Getpid())
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(engineRecord{Engine: engine, Owner: owner})
	if err != nil {
		return nil, fmt.Errorf("failed to encode engine record: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create folder for engine records: %w", err)
	}
	path := filepath.Join(dir, engineRecordPrefix+strconv.Itoa(pid)+engineRecordSuffix)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, fmt.Errorf("failed to write engine record: %w", err)
	}
	return func() { removeEngineRecord(path) }, nil
}

// StopLeftoverEngines ends engines whose CullSnap no longer runs. Engines of
// another CullSnap that is still open are left alone.
func StopLeftoverEngines(cullsnapDir string) error {
	dir := filepath.Join(cullsnapDir, engineRecordDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to look for engine records: %w", err)
	}
	var errs []error
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), engineRecordPrefix) && strings.HasSuffix(entry.Name(), engineRecordSuffix) {
			errs = append(errs, stopIfLeftover(filepath.Join(dir, entry.Name())))
		}
	}
	return errors.Join(errs...)
}

func stopIfLeftover(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read engine record: %w", err)
	}
	var record engineRecord
	if err := json.Unmarshal(data, &record); err != nil {
		// Cut off by a crash. It does not say which process to stop.
		logger.Log.Warn("vlm: removing unreadable engine record", slog.String("path", path), slog.Any("error", err))
		removeEngineRecord(path)
		return nil
	}
	if record.Owner.isRunning() {
		return nil
	}
	// Opened before the check, because where the system allows it, this holds on to
	// the process: if it ends now, Kill can't reach another one with its number.
	engine, findErr := os.FindProcess(int(record.Engine.PID))
	if findErr == nil {
		defer func() { _ = engine.Release() }()
	}
	if record.Engine.isRunning() {
		if findErr != nil {
			return fmt.Errorf("failed to find leftover engine: %w", findErr)
		}
		logger.Log.Info("vlm: stopping an engine left over from an earlier session", slog.Int("pid", int(record.Engine.PID)))
		if err := engine.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("failed to stop leftover engine: %w", err)
		}
	}
	removeEngineRecord(path)
	return nil
}

func removeEngineRecord(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) && logger.Log != nil {
		logger.Log.Warn("vlm: failed to remove engine record", slog.String("path", path), slog.Any("error", err))
	}
}
