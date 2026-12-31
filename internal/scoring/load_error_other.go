//go:build !windows

package scoring

// explainLoadError returns the error of loading ONNX Runtime as it is. Only
// Windows has a cause that the user can fix.
func explainLoadError(err error) error { return err }
