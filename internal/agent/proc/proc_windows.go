//go:build windows

package proc

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// tree is the job object that holds the program and everything it starts.
type tree struct{ job windows.Handle }

// command builds the command for a program. A batch file is run by cmd.exe either
// way, so it is named here with a command line that cmd.exe reads as intended:
// the standard library's quoting is made for programs, not for cmd.exe.
func command(path string, args []string) (*exec.Cmd, error) {
	// Windows ignores dots and spaces at the end of a name.
	switch strings.ToLower(filepath.Ext(strings.TrimRight(path, ". "))) {
	case ".exe", ".com":
		return newCommand(path, args), nil
	case ".cmd", ".bat":
		line, err := batchCommandLine(path, args)
		if err != nil {
			return nil, err
		}
		system, err := windows.GetSystemDirectory()
		if err != nil {
			return nil, fmt.Errorf("failed to find cmd.exe: %w", err)
		}
		cmd := newCommand(filepath.Join(system, "cmd.exe"), nil)
		cmd.SysProcAttr.CmdLine = line
		return cmd, nil
	default:
		// Without a known ending the system would pick one, perhaps a batch file.
		return nil, fmt.Errorf("%s is not a program", filepath.Base(path))
	}
}

// startTree creates the program suspended, puts it into a job and only then lets
// it run, so that nothing it starts can escape the job.
func startTree(cmd *exec.Cmd) (tree, error) {
	job, err := newJob()
	if err != nil {
		return tree{}, err
	}
	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return tree{}, err
	}
	if err := adopt(job, uint32(cmd.Process.Pid)); err != nil {
		killErr := cmd.Process.Kill()
		waitErr := cmd.Wait()
		_ = windows.CloseHandle(job)
		return tree{}, errors.Join(err, killErr, ignoreExit(waitErr))
	}
	return tree{job: job}, nil
}

func ignoreExit(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil
	}
	return err
}

// newJob creates a job that the system ends when its last handle closes, also
// when that is because CullSnap crashed.
func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create a job: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { // #nosec G103 -- how this call takes its settings
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("failed to set up the job: %w", err)
	}
	return job, nil
}

// adopt puts the suspended process into the job and lets it run.
func adopt(job windows.Handle, pid uint32) error {
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return fmt.Errorf("failed to open the program: %w", err)
	}
	defer windows.CloseHandle(process) //nolint:errcheck // nothing to do about it
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		return fmt.Errorf("failed to put the program into its job: %w", err)
	}
	return resume(pid)
}

// resume starts the only thread of a process that was created suspended.
func resume(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("failed to list threads: %w", err)
	}
	defer windows.CloseHandle(snapshot) //nolint:errcheck // nothing to do about it

	entry := windows.ThreadEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	resumed := 0
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return fmt.Errorf("failed to open the program's thread: %w", err)
		}
		_, err = windows.ResumeThread(thread)
		_ = windows.CloseHandle(thread)
		if err != nil {
			return fmt.Errorf("failed to let the program run: %w", err)
		}
		resumed++
	}
	if !errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
		return fmt.Errorf("failed to list threads: %w", err)
	}
	if resumed == 0 {
		return errors.New("the program has no thread to start")
	}
	return nil
}

// children is empty on Windows: the job knows them all.
func (t tree) children() []processID { return nil }

// kill ends every process in the job.
func (t tree) kill() {
	// Fails only for a handle that is closed, whose processes have ended with it.
	_ = windows.TerminateJobObject(t.job, 1)
}

func (t tree) end([]processID, bool) { t.kill() }

func (t tree) release() { _ = windows.CloseHandle(t.job) }
