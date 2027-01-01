// Command logo writes every icon file of the app from the drawing in
// internal/logo. Run it from the repository's root after changing the drawing:
//
//	go run ./tools/logo
package main

import (
	"cullsnap/internal/logo"
	"log"
	"os"
	"path/filepath"
)

func main() {
	files, err := logo.Files()
	if err != nil {
		log.Fatalf("failed to draw the logo: %v", err)
	}
	for path, data := range files {
		if err := os.WriteFile(filepath.FromSlash(path), data, 0o600); err != nil {
			log.Fatalf("failed to write %s: %v", path, err)
		}
		log.Printf("wrote %s (%d bytes)", path, len(data))
	}
}
