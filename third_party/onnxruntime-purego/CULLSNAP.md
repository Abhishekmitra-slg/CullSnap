# onnxruntime-purego, with Windows support

A copy of `github.com/shota3506/onnxruntime-purego`
`v0.0.0-20260315223538-8db8bd7424b2` (MIT, see `LICENSE`), used through a
`replace` line in the top `go.mod`. Upstream does not build for Windows.

Left out: `genai/`, examples, tools and tests.

Changed:

- `onnxruntime/library_unix.go`, `library_windows.go` (new): load the library
  per system, and pass model paths as `wchar_t` on Windows.
- `onnxruntime/runtime.go`, `session.go`: call them.
- `onnxruntime/env.go`, `internal/api`: ONNX Runtime's telemetry is turned off before every
  new environment is created. Keep this when replacing the copy.
- `onnxruntime/value.go`, `session.go`: a tensor keeps the Go slice it was made
  of, which upstream lets the collector free while native code still reads it.
  Keep this when replacing the copy.
- `go.mod`: needs `golang.org/x/sys`.

To compare with upstream: `diff -r "$(go mod download -json github.com/shota3506/onnxruntime-purego@v0.0.0-20260315223538-8db8bd7424b2 | sed -n 's/.*"Dir": "\(.*\)",/\1/p')" third_party/onnxruntime-purego`

Drop this folder once upstream builds for Windows.
