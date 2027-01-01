package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	containerName = "cullsnap-lock-trial"
	// PROC_THREAD_ATTRIBUTE_SECURITY_CAPABILITIES
	securityCapabilities = 0x00020009
)

// capabilities is SECURITY_CAPABILITIES.
type capabilities struct {
	container *windows.SID
	list      *windows.SIDAndAttributes
	count     uint32
	reserved  uint32
}

// container creates the AppContainer, or finds the one of an earlier run.
func container() (*windows.SID, error) {
	userenv := windows.NewLazySystemDLL("userenv.dll")
	name, err := windows.UTF16PtrFromString(containerName)
	if err != nil {
		return nil, err
	}
	var sid *windows.SID
	result, _, _ := userenv.NewProc("CreateAppContainerProfile").Call(
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)),
		0, 0, uintptr(unsafe.Pointer(&sid)))
	if result == 0 {
		return sid, nil
	}
	result, _, _ = userenv.NewProc("DeriveAppContainerSidFromAppContainerName").Call(
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&sid)))
	if result != 0 {
		return nil, fmt.Errorf("no container: HRESULT %#x", result)
	}
	return sid, nil
}

// grant lets the container reach a folder or a file, by its access list.
func grant(sid *windows.SID, path, rights string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		rights = "(OI)(CI)" + rights
	}
	out, err := exec.Command("icacls", filepath.Clean(path), "/grant", "*"+sid.String()+":"+rights, "/T", "/C", "/Q").CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls %s: %w: %s", path, err, out)
	}
	return nil
}

// locked starts the program in an AppContainer with this program's pipes and
// waits for it. The network capability is internetClient; for a server on this
// computer, as the stand-in model, the trial adds a loopback exemption.
func locked(r rules, command []string) (int, error) {
	sid, err := container()
	if err != nil {
		return 0, err
	}
	for _, path := range r.read {
		if err := grant(sid, path, "(RX)"); err != nil {
			return 0, err
		}
	}
	for _, path := range r.write {
		if err := grant(sid, path, "(M)"); err != nil {
			return 0, err
		}
	}
	if out, err := exec.Command("CheckNetIsolation", "LoopbackExempt", "-a", "-p="+sid.String()).CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "locktrial: no loopback exemption: %v: %s\n", err, out)
	}
	internet, err := windows.StringToSid("S-1-15-3-1")
	if err != nil {
		return 0, err
	}
	capability := windows.SIDAndAttributes{Sid: internet, Attributes: windows.SE_GROUP_ENABLED}
	security := capabilities{container: sid, list: &capability, count: 1}

	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer attributes.Delete()
	if err := attributes.Update(securityCapabilities, unsafe.Pointer(&security), unsafe.Sizeof(security)); err != nil {
		return 0, err
	}

	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Flags = windows.STARTF_USESTDHANDLES
	startup.StdInput = windows.Handle(os.Stdin.Fd())
	startup.StdOutput = windows.Handle(os.Stdout.Fd())
	startup.StdErr = windows.Handle(os.Stderr.Fd())
	for _, handle := range []windows.Handle{startup.StdInput, startup.StdOutput, startup.StdErr} {
		if err := windows.SetHandleInformation(handle, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return 0, fmt.Errorf("a pipe can't be passed on: %w", err)
		}
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(command))
	if err != nil {
		return 0, err
	}
	var process windows.ProcessInformation
	err = windows.CreateProcess(nil, line, nil, nil, true,
		windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &startup.StartupInfo, &process)
	if err != nil {
		return 0, fmt.Errorf("CreateProcess in the container: %w", err)
	}
	defer func() {
		err = errors.Join(err, windows.CloseHandle(process.Thread), windows.CloseHandle(process.Process))
	}()
	if _, err := windows.WaitForSingleObject(process.Process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process.Process, &code); err != nil {
		return 0, err
	}
	return int(code), nil
}
