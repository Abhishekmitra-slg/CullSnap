package onnxruntime

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// loadLibrary loads the DLL and returns its handle. What the DLL itself needs is
// only taken from System32, so that a DLL planted next to it, next to the program
// or in the current folder is never loaded.
func loadLibrary(path string) (uintptr, error) {
	handle, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return 0, fmt.Errorf("LoadLibraryEx %s: %w", path, err)
	}
	return uintptr(handle), nil
}

// ortPath encodes a file path as ORTCHAR_T, which is the 16-bit wchar_t on
// Windows. The function is declared with a byte pointer, so the type is changed.
func ortPath(path string) (*byte, error) {
	wide, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	return (*byte)(unsafe.Pointer(wide)), nil
}
