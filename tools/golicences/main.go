// Command golicences writes the licence texts of the Go code in the app to
// frontend/src/components/licences-go.json. Run it from the repository's root
// after a change to go.mod; a test fails until then.
//
//	go run ./tools/golicences
package main

import (
	"context"
	"cullsnap/internal/licences"
	"log"
	"os"
)

func main() {
	entries, err := licences.Collect(context.Background(), ".")
	if err != nil {
		log.Fatalf("failed to collect the licences: %v", err)
	}
	data, err := licences.Encode(entries)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(licences.Target, data, 0o600); err != nil {
		log.Fatalf("failed to write %s: %v", licences.Target, err)
	}
	log.Printf("wrote %d licences to %s", len(entries), licences.Target)
}
