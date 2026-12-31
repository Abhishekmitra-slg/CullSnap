package main

import (
	"cullsnap/internal/agent/bridge"
	"os"
)

func main() {
	code, _ := bridge.Main(os.Args)
	os.Exit(code)
}
