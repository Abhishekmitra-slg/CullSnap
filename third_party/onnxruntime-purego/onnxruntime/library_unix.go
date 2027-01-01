//go:build !windows

package onnxruntime

import "github.com/ebitengine/purego"

// loadLibrary loads the shared library and returns its handle.
func loadLibrary(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

// ortPath encodes a file path as ORTCHAR_T, which is char here.
func ortPath(path string) (*byte, error) {
	terminated := append([]byte(path), 0)
	return &terminated[0], nil
}
