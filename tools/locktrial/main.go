// Command locktrial is the trial of design-agents.md 8.4 (LK-1): it starts a
// program locked in by the system, so that the real agents can be tried inside
// the lock on macOS and Windows. It is not part of the app.
//
//	locktrial [-read dir]... [-write dir]... [-strict] -- program args...
//	locktrial probe -read-file f -list-dir d -write-file f ...
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

type paths []string

func (p *paths) String() string     { return strings.Join(*p, ",") }
func (p *paths) Set(s string) error { *p = append(*p, s); return nil }

// rules are what the locked program may touch.
type rules struct {
	read, write paths
	// strict denies every read that is not listed (macOS); without it only the
	// folders that hold a person's files are denied.
	strict bool
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		probe(os.Args[2:])
		return
	}
	var r rules
	flag.Var(&r.read, "read", "a folder the program may read")
	flag.Var(&r.write, "write", "a folder or file the program may read and write")
	flag.BoolVar(&r.strict, "strict", false, "deny every read that is not listed")
	flag.Parse()
	if flag.NArg() == 0 {
		log.Fatal("no program given")
	}
	code, err := locked(r, flag.Args())
	if err != nil {
		log.Fatalf("the lock could not be set: %v", err)
	}
	os.Exit(code)
}

// probe says what it can reach; it is run inside the lock.
func probe(args []string) {
	set := flag.NewFlagSet("probe", flag.ExitOnError)
	var read, list, write, dial paths
	set.Var(&read, "read-file", "a file to read")
	set.Var(&list, "list-dir", "a folder to list")
	set.Var(&write, "write-file", "a file to write")
	set.Var(&dial, "dial", "an address to connect to")
	keychain := set.String("keychain", "", "a keychain item to read (macOS)")
	if err := set.Parse(args); err != nil {
		log.Fatal(err)
	}
	say := func(what, target string, err error) {
		result := "allowed"
		if err != nil {
			result = "denied (" + err.Error() + ")"
		}
		fmt.Printf("PROBE %s %s: %s\n", what, target, result)
	}
	for _, path := range read {
		file, err := os.Open(path)
		if err == nil {
			_, err = io.ReadAll(file)
			_ = file.Close()
		}
		say("read", path, err)
	}
	for _, path := range list {
		_, err := os.ReadDir(path)
		say("list", path, err)
	}
	for _, path := range write {
		say("write", path, os.WriteFile(path, []byte("probe"), 0o600))
	}
	for _, address := range dial {
		connection, err := net.DialTimeout("tcp", address, 10*time.Second)
		if err == nil {
			_ = connection.Close()
		}
		say("dial", address, err)
	}
	if *keychain != "" {
		out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", *keychain, "-w").CombinedOutput()
		if err != nil {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
		say("keychain", *keychain, err)
	}
}
