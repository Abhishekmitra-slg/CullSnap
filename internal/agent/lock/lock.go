// Package lock has the system keep an agent's program away from the person's
// files, whatever the program's own settings say (design-agents.md 8.4). macOS
// and Linux have one; Windows has none.
package lock

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Rules is what a locked program may reach of the person's files. The system's
// own folders are always readable, and the network stays open, because the
// program needs its service.
type Rules struct {
	// Read holds the folders and files it may read: its own program and
	// CullSnap's, which it starts for the tools.
	Read []string
	// Write holds the folders it may read and write.
	Write []string
	// SocketDir is the folder of the tools' socket, the only local socket of a
	// file that it may connect to.
	SocketDir string
}

// systemFolders are read by any program that starts at all.
var systemFolders = []string{"/System", "/usr", "/bin", "/sbin", "/Library", "/private/etc", "/private/var/db", "/dev"}

// services are the ones an agent needs: logging, names of users and hosts, the
// network's settings and certificates.
var services = []string{
	"com.apple.logd", "com.apple.system.logger", "com.apple.system.notification_center",
	"com.apple.system.opendirectoryd.libinfo", "com.apple.system.opendirectoryd.membership",
	"com.apple.bsd.dirhelper", "com.apple.trustd", "com.apple.trustd.agent",
	"com.apple.SystemConfiguration.configd", "com.apple.SystemConfiguration.DNSConfiguration",
	"com.apple.networkd", "com.apple.dnssd.service", "com.apple.PowerManagement.control",
}

// profile writes the rules in the sandbox's language. Paths go in as
// parameters and never into the text, so that no name of a folder can add to
// the rules or take from them. The last rule that fits wins.
func profile(rules Rules, resolve func(string) (string, error)) (text string, parameters []string, err error) {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n")
	// A program that is not locked must not be asked to do what this one can't:
	// by Apple events, by opening a file with its program, or as a job of launchd.
	b.WriteString("(deny appleevent-send)\n(deny lsopen)\n(deny job-creation)\n")
	// Files, by every operation on them. A program's libraries still load, and
	// its terminals still answer.
	b.WriteString("(deny file*)\n")
	b.WriteString("(allow file-map-executable) (allow file-test-existence) (allow file-ioctl (subpath \"/dev\"))\n")
	// Other programs' settings, and the services of the system, which hold the
	// clipboard and the screen, except the ones an agent needs to reach its own.
	b.WriteString("(deny user-preference-write) (deny user-preference-read)\n(deny mach-lookup)\n(allow mach-lookup")
	for _, service := range services {
		b.WriteString(" (global-name " + strconv.Quote(service) + ")")
	}
	b.WriteString(")\n")
	// Other programs: no signals, no looking into them, and not the variables
	// they were started with, where keys often are.
	for _, operation := range []string{"signal", "process-info*"} {
		b.WriteString("(deny " + operation + ") (allow " + operation + " (target self)) (allow " + operation + " (target same-sandbox))\n")
	}
	b.WriteString("(deny sysctl-read (sysctl-name-prefix \"kern.procargs\"))\n")
	// Names and sizes of the folders above are needed to resolve a path.
	b.WriteString("(allow file-read-metadata)\n(allow file-read* (literal \"/\")")
	for _, folder := range systemFolders {
		b.WriteString(" (subpath " + strconv.Quote(folder) + ")")
	}
	b.WriteString(")\n")
	b.WriteString("(allow file-write* (literal \"/dev/null\") (literal \"/dev/dtracehelper\") (subpath \"/dev/fd\") (literal \"/dev/tty\"))\n")
	// Nor another terminal, where it could read what the person types.
	b.WriteString("(deny file-read* file-write* (regex #\"^/dev/ttys\"))\n")

	// A socket of a file is a way to a program outside the lock, such as Docker
	// or ssh-agent. The one that answers names stays.
	b.WriteString("(deny network-outbound (remote unix-socket))\n")
	b.WriteString("(allow network-outbound (remote unix-socket (path-literal \"/private/var/run/mDNSResponder\")))\n")

	add := func(path string) (string, error) {
		real, err := resolve(path)
		if err != nil {
			return "", fmt.Errorf("failed to resolve a folder of the lock: %w", err)
		}
		name := "P" + strconv.Itoa(len(parameters))
		parameters = append(parameters, name+"="+real)
		return "(param \"" + name + "\")", nil
	}
	for _, list := range []struct {
		paths []string
		rule  string
	}{{rules.Read, "file-read*"}, {rules.Write, "file-read* file-write*"}} {
		for _, path := range list.paths {
			param, err := add(path)
			if err != nil {
				return "", nil, err
			}
			b.WriteString("(allow " + list.rule + " (subpath " + param + "))\n")
		}
	}
	if rules.SocketDir != "" {
		param, err := add(rules.SocketDir)
		if err != nil {
			return "", nil, err
		}
		b.WriteString("(allow network-outbound (remote unix-socket (subpath " + param + ")))\n")
		b.WriteString("(allow file-read* file-write* (subpath " + param + "))\n")
	}
	return b.String(), parameters, nil
}

// command is the program and arguments that start path inside the lock.
func command(sandbox string, rules Rules, path string, args []string) (string, []string, error) {
	text, parameters, err := profile(rules, filepath.EvalSymlinks)
	if err != nil {
		return "", nil, err
	}
	wrapped := make([]string, 0, 2*len(parameters)+3+len(args))
	for _, parameter := range parameters {
		wrapped = append(wrapped, "-D", parameter)
	}
	wrapped = append(wrapped, "-p", text, path)
	return sandbox, append(wrapped, args...), nil
}
