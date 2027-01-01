// Package find looks for assistants that the person installed themselves. It
// starts none of them: what it says about one is read from files.
package find

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Program is a program found on this computer.
type Program struct {
	// Path is the file itself, with every link resolved: it is what is started.
	Path string
	// Version is "" where no file says it.
	Version string
	// Size and Modified tell later that the program was updated.
	Size     int64
	Modified int64
}

// ErrUnsafe reports a program that another user of this computer could change.
var ErrUnsafe = errors.New("other users of this computer can change this program")

// versionManagers are programs that many commands link to, and that tell by the
// name they were started with which one is meant. Starting the file itself, as
// CullSnap does, would not be that command.
var versionManagers = []string{"volta-shim", "mise"}

// Places returns the folders to look in, without double or relative ones. paths
// are search paths as PATH holds them: the app's own is short when it was started
// from the Dock, so the login shell's belongs here too.
func Places(home string, paths ...string) []string {
	var dirs []string
	for _, list := range paths {
		dirs = append(dirs, filepath.SplitList(list)...)
	}
	if runtime.GOOS == "windows" {
		if data := os.Getenv("APPDATA"); data != "" {
			dirs = append(dirs, filepath.Join(data, "npm"))
		}
	} else {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	}
	if home != "" {
		for _, folder := range []string{".local/bin", ".npm-global/bin", ".bun/bin"} {
			dirs = append(dirs, filepath.Join(home, filepath.FromSlash(folder)))
		}
		if newest := newestNode(filepath.Join(home, ".nvm", "versions", "node")); newest != "" {
			dirs = append(dirs, newest)
		}
	}
	seen := map[string]bool{}
	// A relative folder would mean whatever folder the app happens to be in.
	return slices.DeleteFunc(dirs, func(dir string) bool {
		skip := !filepath.IsAbs(dir) || seen[filepath.Clean(dir)]
		seen[filepath.Clean(dir)] = true
		return skip
	})
}

// newestNode returns the bin folder of the newest Node that nvm installed.
func newestNode(versions string) string {
	entries, err := os.ReadDir(versions)
	if err != nil || len(entries) == 0 {
		return ""
	}
	newest := slices.MaxFunc(entries, func(a, b fs.DirEntry) int { return Compare(a.Name(), b.Name()) })
	return filepath.Join(versions, newest.Name(), "bin")
}

// Compare orders versions such as "v2.18.0" by their numbers. What follows a
// "-" or "+" is not looked at.
func Compare(a, b string) int {
	numbers := func(v string) (n [3]int) {
		v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
		v, _, _ = strings.Cut(v, "+")
		for i, part := range strings.SplitN(v, ".", 3) {
			n[i], _ = strconv.Atoi(part)
		}
		return n
	}
	x, y := numbers(a), numbers(b)
	return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]), cmp.Compare(x[2], y[2]))
}

// Search returns the programs of these names in dirs, each file once and only
// ones that Check accepts. pkg is the name of the command's npm package, or "".
func Search(dirs, commands []string, pkg string) []Program {
	var found []Program
	seen := map[string]bool{}
	for _, dir := range dirs {
		for _, command := range commands {
			for _, name := range fileNames(command) {
				program, err := Check(filepath.Join(dir, name))
				if err != nil || seen[program.Path] {
					continue
				}
				seen[program.Path] = true
				program.Version = Version(program.Path, pkg)
				found = append(found, program)
			}
		}
	}
	return found
}

// fileNames are the files that a command can be.
func fileNames(command string) []string {
	if runtime.GOOS == "windows" {
		return []string{command + ".exe", command + ".cmd"}
	}
	return []string{command}
}

// Check returns the program a path names, and refuses one that is not a program
// or that another user could change. It is asked again before every start.
func Check(path string) (Program, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Program{}, fmt.Errorf("failed to find the program: %w", err)
	}
	if real, err = filepath.Abs(real); err != nil {
		return Program{}, fmt.Errorf("failed to find the program: %w", err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return Program{}, fmt.Errorf("failed to read the program: %w", err)
	}
	name := strings.TrimSuffix(filepath.Base(real), filepath.Ext(real))
	if !info.Mode().IsRegular() || !executable(info) || slices.Contains(versionManagers, strings.ToLower(name)) {
		return Program{}, fmt.Errorf("%s is not a program that can be started", filepath.Base(real))
	}
	if err := safe(real, info); err != nil {
		return Program{}, err
	}
	return Program{Path: real, Size: info.Size(), Modified: info.ModTime().UnixNano()}, nil
}

// Version reads the version of the npm package pkg that the program belongs to:
// above the file itself, or for a shim of Windows below the shim's folder. It is
// "" where no package.json of that name says one: others nearby, such as one in
// the home folder, are of something else.
func Version(path, pkg string) string {
	if pkg == "" {
		return ""
	}
	var folders []string
	for folder, i := filepath.Dir(path), 0; i < 4; folder, i = filepath.Dir(folder), i+1 {
		folders = append(folders, folder)
	}
	if strings.EqualFold(filepath.Ext(path), ".cmd") {
		folders = []string{filepath.Join(filepath.Dir(path), "node_modules", filepath.FromSlash(pkg))}
	}
	for _, folder := range folders {
		file, err := os.Open(filepath.Join(folder, "package.json"))
		if err != nil {
			continue
		}
		var described struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		err = json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&described)
		_ = file.Close()
		if err == nil && described.Name == pkg && len(described.Version) <= 40 {
			return described.Version
		}
	}
	return ""
}
