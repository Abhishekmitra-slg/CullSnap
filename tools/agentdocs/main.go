// Command agentdocs writes the generated part of the files for AI agents and
// then checks all of them (internal/agentdocs). `make generate` runs it.
package main

import (
	"cullsnap/internal/agentdocs"
	"fmt"
	"log"
	"os"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to read the current folder: %w", err)
	}
	root, err := agentdocs.Root(dir)
	if err != nil {
		return fmt.Errorf("failed to find the repository: %w", err)
	}
	if err := agentdocs.Write(root); err != nil {
		return err
	}
	problems, err := agentdocs.Check(root)
	if err != nil {
		return err
	}
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if len(problems) > 0 {
		return fmt.Errorf("the files for AI agents have %d mistakes", len(problems))
	}
	return nil
}
