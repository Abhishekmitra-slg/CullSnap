//go:build bindings

package main

import "log"

// exitWithReason only fails, because "wails build" runs this variant to write the
// bindings. A window for the error would write bindings without any methods.
func exitWithReason(reason error) {
	log.Fatal(reason)
}
