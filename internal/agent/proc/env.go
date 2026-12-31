package proc

import (
	"runtime"
	"slices"
	"strings"
)

var (
	unixVariables = []string{
		"HOME", "PATH", "USER", "LOGNAME", "SHELL", "LANG", "TMPDIR",
		// Without these an agent can't open the browser to sign in on Linux.
		"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS",
	}
	unixPrefixes     = []string{"LC_", "XDG_"}
	windowsVariables = []string{
		"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATH", "PATHEXT", "TEMP", "TMP",
		"USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "ProgramData",
		"ProgramFiles", "ProgramFiles(x86)", "USERNAME", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE",
	}
	// networkVariables let the program reach its service from behind a proxy.
	networkVariables = []string{
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY",
		"http_proxy", "https_proxy", "no_proxy", "all_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	}
	// No program gets these, whatever asks for them: CullSnap's own settings and
	// secrets, and the two that make Node load code of someone's choosing.
	ownPrefix      = "CULLSNAP_"
	neverVariables = []string{"GOOGLE_DRIVE_CLIENT_ID", "GOOGLE_DRIVE_CLIENT_SECRET", "NODE_OPTIONS", "NODE_PATH"}
)

// Environment builds the environment of an agent's program from nothing, rather
// than passing on CullSnap's own, which can hold keys and settings that change
// what a program loads. parent is normally os.Environ(). passThrough names
// further variables to copy from it, and set holds variables to set, which win.
func Environment(parent, passThrough []string, set map[string]string) []string {
	return environment(runtime.GOOS, parent, passThrough, set)
}

func environment(goos string, parent, passThrough []string, set map[string]string) []string {
	// Windows ignores the case of variable names.
	fold := func(name string) string {
		if goos == "windows" {
			return strings.ToUpper(name)
		}
		return name
	}
	wanted := unixVariables
	prefixes := unixPrefixes
	if goos == "windows" {
		wanted, prefixes = windowsVariables, nil
	}
	allowed := make(map[string]bool)
	for _, name := range slices.Concat(wanted, networkVariables, passThrough) {
		allowed[fold(name)] = true
	}
	never := func(name string) bool {
		upper := strings.ToUpper(name)
		return strings.HasPrefix(upper, ownPrefix) || slices.Contains(neverVariables, upper)
	}

	values := make(map[string]string) // folded name to "name=value"
	for _, entry := range parent {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || name == "" || never(name) {
			continue
		}
		prefixed := slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
		if allowed[fold(name)] || prefixed {
			values[fold(name)] = entry
		}
	}
	for name, value := range set {
		if !never(name) {
			values[fold(name)] = name + "=" + value
		}
	}
	entries := make([]string, 0, len(values))
	for _, entry := range values {
		entries = append(entries, entry)
	}
	slices.Sort(entries)
	return entries
}
