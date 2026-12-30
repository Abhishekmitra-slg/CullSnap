//go:build !windows

package scoring

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"runtime"
)

const (
	ortVersion     = "1.23.0"
	ortReleaseBase = "https://github.com/microsoft/onnxruntime/releases/download/v" + ortVersion + "/"
)

// LocalInferenceSupported reports whether ONNX models can run on this platform.
// Callers use it to tell "models not downloaded yet" apart from "can never work
// here", because only the first can be fixed by the user.
const LocalInferenceSupported = true

// onnxRuntimeLibName returns the platform-specific library filename.
func onnxRuntimeLibName() string {
	if runtime.GOOS == "darwin" {
		return "libonnxruntime.dylib"
	}
	return "libonnxruntime.so"
}

// ortBuild identifies the runtime library inside one ONNX Runtime release archive.
type ortBuild struct {
	archive string // asset name without ".tgz", also the archive's top folder
	library string // file name inside lib/; the unversioned name is only a link to it
	sha256  string // of the library, not of the archive
}

// ortBuilds maps "goos/goarch" to its pinned build. When changing ortVersion,
// update every hash:
//
//	curl -sL <url> | tar xzO '*/lib/<library>' | shasum -a 256
var ortBuilds = map[string]ortBuild{
	"darwin/arm64": {
		archive: "onnxruntime-osx-arm64-" + ortVersion,
		library: "libonnxruntime." + ortVersion + ".dylib",
		sha256:  "d3859aecdb70ea099f5b5f4185fe16f0527c6680b18731e6e96fc971ec767cca",
	},
	"darwin/amd64": {
		archive: "onnxruntime-osx-x86_64-" + ortVersion,
		library: "libonnxruntime." + ortVersion + ".dylib",
		sha256:  "091d265e49da84ac8eafd6ff76b67688555192a272d784a252d550a858797d6f",
	},
	"linux/amd64": {
		archive: "onnxruntime-linux-x64-" + ortVersion,
		library: "libonnxruntime.so." + ortVersion,
		sha256:  "98b0253652d36c706cd9b873f3e8dc74e107c26cf9694672fb4d88da1c00f250",
	},
}

// currentORTBuild returns the pinned build for this platform.
func currentORTBuild() (ortBuild, error) {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	build, ok := ortBuilds[platform]
	if !ok {
		return ortBuild{}, fmt.Errorf("unsupported platform: %s", platform)
	}
	return build, nil
}

func (b ortBuild) binary() provision.Binary {
	return provision.Binary{
		URL:    ortReleaseBase + b.archive + ".tgz",
		SHA256: b.sha256,
		Unpack: func(archive io.Reader) (io.Reader, error) {
			return findInTgz(archive, b.archive+"/lib/"+b.library)
		},
	}
}

func onnxRuntimeLibPath(cacheDir string) string {
	return filepath.Join(cacheDir, "lib", onnxRuntimeLibName())
}

// InstalledONNXRuntime returns the path of the ONNX Runtime library if the pinned
// build is already installed. It never downloads. A library that is not the
// pinned one is an error, because loading it runs its code.
func InstalledONNXRuntime(cacheDir string) (string, error) {
	build, err := currentORTBuild()
	if err != nil {
		return "", err
	}
	libPath := onnxRuntimeLibPath(cacheDir)
	if err := provision.Verify(libPath, build.sha256); err != nil {
		return "", fmt.Errorf("ONNX Runtime not usable: %w", err)
	}
	return libPath, nil
}

// ProvisionONNXRuntime returns the path of the verified ONNX Runtime library,
// downloading it if it is missing or not the pinned build.
func ProvisionONNXRuntime(ctx context.Context, cacheDir string) (string, error) {
	build, err := currentORTBuild()
	if err != nil {
		return "", err
	}
	libPath := onnxRuntimeLibPath(cacheDir)
	if err := provision.Ensure(ctx, libPath, build.binary()); err != nil {
		return "", fmt.Errorf("provision ONNX Runtime %s: %w", ortVersion, err)
	}
	logger.Log.Debug("scoring: ONNX Runtime ready", "path", libPath, "version", ortVersion)
	return libPath, nil
}

// findInTgz returns the content of the regular file with the given path in a
// .tgz archive.
func findInTgz(archive io.Reader, name string) (io.Reader, error) {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return nil, fmt.Errorf("gzip reader: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s not found in archive", name)
		}
		if err != nil {
			return nil, fmt.Errorf("tar reader: %w", err)
		}
		// Some of the archives prefix every path with "./".
		if header.Typeflag == tar.TypeReg && path.Clean(header.Name) == name {
			return tr, nil
		}
	}
}
