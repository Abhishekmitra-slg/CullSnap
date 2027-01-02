// Command cullsnap-pipe is the `cullsnap` of Windows: a console program that
// carries a command or a harness's messages to the running app. The app carries
// it and writes it out. On macOS and Linux the app's own program does this.
package main

import (
	"cullsnap/internal/connect/pipe"
	"os"
)

// version is set by scripts/wails.sh to the app's own.
var version = "dev"

func main() { os.Exit(pipe.Program(os.Args, version)) }
