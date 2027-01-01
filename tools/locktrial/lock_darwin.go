package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// profile is the sandbox's rules. The last rule that fits wins.
func profile(r rules) (string, error) {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n(deny file-write*)\n")
	if r.strict {
		b.WriteString("(deny file-read*)\n(allow file-read* (literal \"/\")")
		for _, system := range []string{"/System", "/usr", "/bin", "/sbin", "/Library", "/private/etc", "/private/var/db", "/dev"} {
			b.WriteString(" (subpath " + strconv.Quote(system) + ")")
		}
		b.WriteString(")\n")
	} else {
		b.WriteString("(deny file-read* (subpath \"/Users\") (subpath \"/Volumes\") (subpath \"/private/var/folders\") (subpath \"/private/tmp\"))\n")
	}
	// Names and sizes of parents are needed to resolve a path.
	b.WriteString("(allow file-read-metadata)\n")
	for _, list := range []struct {
		paths []string
		rule  string
	}{{r.read, "file-read*"}, {r.write, "file-read* file-write*"}} {
		for _, path := range list.paths {
			real, err := filepath.EvalSymlinks(path)
			if err != nil {
				return "", fmt.Errorf("failed to resolve %s: %w", path, err)
			}
			b.WriteString("(allow " + list.rule + " (subpath " + strconv.Quote(real) + "))\n")
		}
	}
	b.WriteString("(allow file-write* (literal \"/dev/null\") (literal \"/dev/dtracehelper\") (subpath \"/dev/fd\") (regex #\"^/dev/tty\"))\n")
	return b.String(), nil
}

// locked replaces this program with the sandboxed one, so that it keeps the
// process id and the pipes.
func locked(r rules, command []string) (int, error) {
	text, err := profile(r)
	if err != nil {
		return 0, err
	}
	args := append([]string{"/usr/bin/sandbox-exec", "-p", text}, command...)
	return 0, syscall.Exec(args[0], args, os.Environ())
}
