package vlm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type tarMember struct {
	name string
	body string
	link string // makes the member a symlink
	kind byte   // overrides the type
}

// engineMembers is a small but realistic release: a program, a library with its
// version links, and files that must be left out.
func engineMembers() []tarMember {
	root := llamaServerRelease + "/"
	members := []tarMember{
		{name: root, kind: tar.TypeDir},
		{name: root + "llama-server", body: "server"},
		{name: root + "LICENSE", body: "license"},
		{name: root + "llama-cli", body: "not needed"},
		{name: root + "nested/llama-server", body: "not in the release folder"},
		{name: "llama-server", body: "outside the release folder"},
	}
	if runtime.GOOS == "windows" {
		// Links need a privilege there, and no Windows build is installed anyway.
		return append(members, tarMember{name: root + "libllama.so.1", body: "library"})
	}
	return append(members,
		// Listed before its target, as in the real Linux archive.
		tarMember{name: root + "libllama.so.1", link: "libllama.so.1.1.1"},
		tarMember{name: root + "libllama.so.1.1.1", body: "library"},
	)
}

func buildTarGz(t *testing.T, members []tarMember) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for _, m := range members {
		h := &tar.Header{Name: m.name, Typeflag: tar.TypeReg, Mode: 0o777, Size: int64(len(m.body))}
		if m.link != "" {
			h.Typeflag, h.Linkname = tar.TypeSymlink, m.link
		}
		if m.kind != 0 {
			h.Typeflag = m.kind
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatalf("write header %q: %v", m.name, err)
		}
		if _, err := w.Write([]byte(m.body)); err != nil {
			t.Fatalf("write body %q: %v", m.name, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func dirNames(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return strings.Join(names, " ")
}

func TestExtractLlamaServer(t *testing.T) {
	home := t.TempDir()
	archive := filepath.Join(home, "engine.tar.gz")
	writeTestFile(t, archive, string(buildTarGz(t, engineMembers())))
	dest := LlamaServerDir(home)
	writeTestFile(t, filepath.Join(dest, "leftover"), "from a broken install")

	if LlamaServerRuntimeReady(home) {
		t.Fatal("engine reported ready before it was installed")
	}
	if _, err := ExtractLlamaServer(archive, dest); err != nil {
		t.Fatalf("ExtractLlamaServer: %v", err)
	}
	if !LlamaServerRuntimeReady(home) {
		t.Error("engine not reported ready after install")
	}

	want := "LICENSE libllama.so.1 libllama.so.1.1.1 llama-server"
	if runtime.GOOS == "windows" {
		want = "LICENSE libllama.so.1 llama-server"
	}
	if got := dirNames(t, dest); got != want {
		t.Errorf("installed files = %q, want %q", got, want)
	}
	if got := dirNames(t, filepath.Dir(dest)); got != llamaServerRelease {
		t.Errorf("bin folder = %q, want only %q", got, llamaServerRelease)
	}
	if body, err := os.ReadFile(filepath.Join(dest, "libllama.so.1")); err != nil || string(body) != "library" {
		t.Errorf("library link = %q, %v", body, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(LlamaServerBinaryPath(home))
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm&0o111 == 0 || perm&0o022 != 0 {
			t.Errorf("llama-server mode = %v, want executable and not writable by others", perm)
		}
	}
}

// TestExtractLlamaServerRejects verifies that a bad archive leaves nothing
// behind that could be mistaken for an installed engine.
func TestExtractLlamaServerRejects(t *testing.T) {
	root := llamaServerRelease + "/"
	server := tarMember{name: root + "llama-server", body: "server"}
	tests := []struct {
		name    string
		members []tarMember
	}{
		{"no server", []tarMember{{name: root + "libllama.so", body: "x"}}},
		{"empty server", []tarMember{{name: root + "llama-server"}}},
		{"server is a link", []tarMember{{name: root + "llama-server", link: "libllama.so"}, {name: root + "libllama.so", body: "x"}}},
		{"absolute link", []tarMember{server, {name: root + "libevil.so", link: "/etc/passwd"}}},
		{"link to parent", []tarMember{server, {name: root + "libevil.so", link: "../libevil.so"}}},
		{"link to unneeded file", []tarMember{server, {name: root + "libevil.so", link: "llama-cli"}}},
		{"broken link", []tarMember{server, {name: root + "libevil.so", link: "libmissing.so"}}},
		{"hard link", []tarMember{server, {name: root + "libevil.so", kind: tar.TypeLink}}},
		{"device", []tarMember{server, {name: root + "libevil.so", kind: tar.TypeChar}}},
		{"duplicate file", []tarMember{server, server}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			archive := filepath.Join(home, "engine.tar.gz")
			writeTestFile(t, archive, string(buildTarGz(t, tt.members)))
			if _, err := ExtractLlamaServer(archive, LlamaServerDir(home)); err == nil {
				t.Fatal("expected an error")
			}
			if got := dirNames(t, filepath.Join(home, "bin")); got != "" {
				t.Errorf("left behind: %q", got)
			}
		})
	}

	t.Run("not an archive", func(t *testing.T) {
		home := t.TempDir()
		archive := filepath.Join(home, "engine.tar.gz")
		writeTestFile(t, archive, "<html>error page</html>")
		if _, err := ExtractLlamaServer(archive, LlamaServerDir(home)); err == nil {
			t.Fatal("expected an error")
		}
	})
}

func TestLlamaMemberName(t *testing.T) {
	root := llamaServerRelease + "/"
	tests := []struct {
		member, want string
		ok           bool
	}{
		{root + "llama-server", "llama-server", true},
		{root + "libllama.so.1", "libllama.so.1", true},
		{root, "", false},
		{root + "..", "", false},
		{root + "../libevil.so", "", false},
		{root + "a/libevil.so", "", false},
		{root + `..\libevil.so`, "", false},
		{root + "C:libevil.so", "", false},
		{"/" + root + "llama-server", "", false},
		{"other/llama-server", "", false},
	}
	for _, tt := range tests {
		name, ok := llamaMemberName(tt.member)
		if ok != tt.ok || (ok && name != tt.want) {
			t.Errorf("llamaMemberName(%q) = %q, %v, want %q, %v", tt.member, name, ok, tt.want, tt.ok)
		}
	}
}

// TestRemoveLlamaServers guards the shared bin folder: old engines have to go,
// but ffmpeg and dcraw live there too.
func TestRemoveLlamaServers(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	for _, name := range []string{
		"ffmpeg", "ffprobe", "dcraw", "dcraw.exe", "libother.so",
		"llama-server", "llama-server.zip", "llama-server.zip.partial",
		"libllama.dylib", "libggml-cpu.so", "libmtmd_shared.so", "ggml-metal.metal", "ggml-common.h",
		"llama-b1.tar.gz.partial", "llama-b1/llama-server", llamaExtractPrefix + "123/x",
		llamaServerRelease + "/llama-server",
	} {
		writeTestFile(t, filepath.Join(bin, name), "x")
	}

	if err := RemoveOldLlamaServers(home); err != nil {
		t.Fatal(err)
	}
	const others = "dcraw dcraw.exe ffmpeg ffprobe libother.so"
	if got, want := dirNames(t, bin), others+" "+llamaServerRelease; got != want {
		t.Errorf("after removing old engines: %q, want %q", got, want)
	}

	if err := RemoveLlamaServer(home); err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, bin); got != others {
		t.Errorf("after removing all engines: %q, want %q", got, others)
	}
	if err := RemoveLlamaServer(filepath.Join(home, "missing")); err != nil {
		t.Errorf("missing folder should not be an error: %v", err)
	}
}
