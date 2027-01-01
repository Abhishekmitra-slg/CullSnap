// Command actiongen writes the files that follow from the list of actions
// (internal/actiongen). `make generate` runs it. With -compare it writes nothing
// and fails if the tools would break a program that worked with an older version.
//
//	go run ./tools/actiongen
//	go run ./tools/actiongen -compare tools-of-main.json
package main

import (
	"cullsnap/internal/actiongen"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

func main() {
	compare := flag.String("compare", "", "a tools.json of an older version to compare with")
	flag.Parse()
	if err := run(*compare); err != nil {
		log.Fatal(err)
	}
}

func run(compare string) error {
	root, err := repository()
	if err != nil {
		return fmt.Errorf("failed to find the repository: %w", err)
	}
	list, err := actiongen.List()
	if err != nil {
		return err
	}
	files, err := actiongen.Files(list)
	if err != nil {
		return err
	}
	if compare != "" {
		return compatible(compare, files[actiongen.ToolsPath])
	}
	for path, data := range files {
		target := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("failed to make the folder of %s: %w", path, err)
		}
		// The files are part of the repository, readable like the rest of it.
		if err := os.WriteFile(target, data, 0o644); err != nil { //nolint:gosec // G306
			return fmt.Errorf("failed to write %s: %w", path, err)
		}
	}
	return nil
}

func compatible(oldPath string, now []byte) error {
	old, err := os.ReadFile(oldPath)
	if err != nil {
		return fmt.Errorf("failed to read the older tools: %w", err)
	}
	breaks, err := actiongen.Compare(old, now)
	if err != nil {
		return fmt.Errorf("failed to compare the tools: %w", err)
	}
	for _, b := range breaks {
		fmt.Println(b)
	}
	if len(breaks) > 0 {
		return errors.New("people's scripts depend on these names: keep them, or raise actions.ToolsVersion and say so in the changelog")
	}
	return nil
}

// repository returns the folder of go.mod, at or above the current one: go
// generate runs the program in the folder of the file that asks for it.
func repository() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("failed to read the current folder: %w", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("there is no go.mod here or above")
		}
		dir = parent
	}
}
