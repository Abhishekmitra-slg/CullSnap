package install

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/logger"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "install")
	if err != nil {
		panic(err)
	}
	if err := logger.Init(filepath.Join(dir, "test.log")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type entry struct {
	name, body string
	kind       byte
}

func tgz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	w := tar.NewWriter(gz)
	for _, e := range entries {
		header := &tar.Header{Name: e.name, Mode: 0o644, Typeflag: e.kind, Size: int64(len(e.body))}
		if e.kind == 0 {
			header.Typeflag = tar.TypeReg
		}
		if header.Typeflag != tar.TypeReg {
			header.Size, header.Linkname = 0, "elsewhere"
		}
		require.NoError(t, w.WriteHeader(header))
		if header.Size > 0 {
			_, err := w.Write([]byte(e.body))
			require.NoError(t, err)
		}
	}
	require.NoError(t, w.Close())
	require.NoError(t, gz.Close())
	return buffer.Bytes()
}

// server holds the files of a pretend registry and answers for every allowed host.
type server struct {
	files map[string][]byte
	url   *url.URL
}

func (s *server) RoundTrip(req *http.Request) (*http.Response, error) {
	local := req.Clone(req.Context())
	local.URL.Scheme, local.URL.Host = s.url.Scheme, s.url.Host
	return http.DefaultTransport.RoundTrip(local)
}

type fixture struct {
	*Installer
	server *server
	agent  catalog.Agent
}

func sum512(data []byte) string {
	sum := sha512.Sum512(data)
	return hex.EncodeToString(sum[:])
}

// treeOf is the tree hash of the files an install should produce.
func treeOf(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(body), 0o644))
	}
	hash, err := TreeHash(context.Background(), dir)
	require.NoError(t, err)
	return hash
}

// setup returns an installer for one npm agent with two packages. The pretend
// Node is served as a plain file, as it is for Windows.
func setup(t *testing.T) *fixture {
	t.Helper()
	agentPackage := tgz(t, entry{name: "package/", kind: tar.TypeDir}, entry{name: "package/index.js", body: "agent"})
	dependency := tgz(t, entry{name: "package/lib/a.js", body: "lib"})
	node := []byte("node program")
	nodeSum := sha256.Sum256(node)

	s := &server{files: map[string][]byte{"/a/-/a.tgz": agentPackage, "/b/-/b.tgz": dependency, "/node": node}}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := s.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(web.Close)
	var err error
	s.url, err = url.Parse(web.URL)
	require.NoError(t, err)

	platform := runtime.GOOS + "/" + runtime.GOARCH
	agent := catalog.Agent{
		ID:        "codex",
		Agreement: catalog.Agreement{Version: "1"},
		Install: catalog.Install{Version: "2.0.0", Kind: catalog.KindNPM, Node: "26.0.0", Platforms: map[string]catalog.Platform{platform: {
			Packages: []catalog.Package{
				{Path: "node_modules/a", URL: "https://registry.npmjs.org/a/-/a.tgz", SHA512: sum512(agentPackage)},
				{Path: "node_modules/b", URL: "https://registry.npmjs.org/b/-/b.tgz", SHA512: sum512(dependency)},
			},
			Tree:       treeOf(t, map[string]string{"node_modules/a/index.js": "agent", "node_modules/b/lib/a.js": "lib"}),
			DownloadMB: 1, DiskMB: 1,
		}}},
		Launch: catalog.Launch{Entry: "node_modules/a/index.js", Args: []string{"--acp"}},
	}
	c := &catalog.Catalog{
		Nodes:  map[string]map[string]catalog.File{"26.0.0": {platform: {URL: "https://nodejs.org/node", SHA256: hex.EncodeToString(nodeSum[:])}}},
		Agents: []catalog.Agent{agent},
	}
	in := New(c, t.TempDir())
	in.client = &http.Client{Transport: s}
	// Node is fetched with the default client, so it is put in place as if it
	// had been downloaded before.
	nodePath, _, err := in.node("26.0.0")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(nodePath), 0o755))
	require.NoError(t, os.WriteFile(nodePath, node, 0o755))
	return &fixture{Installer: in, server: s, agent: agent}
}

func (f *fixture) platform() catalog.Platform { return f.agent.Install.Platforms[f.Installer.platform] }

// leftovers lists what is in the agent's folder.
func (f *fixture) leftovers(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.agentDir("codex"))
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestInstallAndVerify(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_, err := f.Verify(ctx, "codex")
	require.ErrorIs(t, err, ErrNotInstalled)

	var last, total int64
	require.NoError(t, f.Install(ctx, "codex", "1", func(done, of int64) { last, total = done, of }))
	assert.Positive(t, last)
	assert.Equal(t, int64(megabyte), total)
	assert.Equal(t, []string{"2.0.0"}, f.leftovers(t))

	program, err := f.Verify(ctx, "codex")
	require.NoError(t, err)
	node, _, _ := f.node("26.0.0")
	assert.Equal(t, node, program.Path)
	assert.Equal(t, []string{filepath.Join(program.Dir, "node_modules", "a", "index.js"), "--acp"}, program.Args)

	// An archive agent's arguments are a copy of the catalog's.
	f.catalog.Agents[0].Install.Kind = catalog.KindArchive
	archive, err := f.Verify(ctx, "codex")
	require.NoError(t, err)
	archive.Args[0] = "changed"
	assert.Equal(t, "--acp", f.catalog.Agents[0].Launch.Args[0])
	f.catalog.Agents[0].Install.Kind = catalog.KindNPM

	// A second install finds it there and downloads nothing.
	f.server.files = nil
	require.NoError(t, f.Install(ctx, "codex", "1", nil))
}

func TestVerifyNoticesEveryChange(t *testing.T) {
	ctx := context.Background()
	tests := map[string]func(t *testing.T, f *fixture, dir string){
		"changed file": func(t *testing.T, _ *fixture, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "node_modules", "a", "index.js"), []byte("evil"), 0o644))
		},
		"added file": func(t *testing.T, _ *fixture, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "extra.js"), nil, 0o644))
		},
		"missing file": func(t *testing.T, _ *fixture, dir string) {
			require.NoError(t, os.Remove(filepath.Join(dir, "node_modules", "b", "lib", "a.js")))
		},
		"changed Node": func(t *testing.T, f *fixture, _ string) {
			node, _, _ := f.node("26.0.0")
			require.NoError(t, os.WriteFile(node, []byte("other"), 0o755))
		},
		"added link": func(t *testing.T, _ *fixture, dir string) {
			if err := os.Symlink(t.TempDir(), filepath.Join(dir, "link")); err != nil {
				t.Skip("links need rights here")
			}
		},
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			require.NoError(t, f.Install(ctx, "codex", "1", nil))
			program, err := f.Verify(ctx, "codex")
			require.NoError(t, err)
			change(t, f, program.Dir)
			_, err = f.Verify(ctx, "codex")
			require.ErrorIs(t, err, ErrChanged)
		})
	}
}

func TestInstallAgainRepairs(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	require.NoError(t, f.Install(ctx, "codex", "1", nil))
	program, err := f.Verify(ctx, "codex")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(program.Dir, "extra"), nil, 0o644))

	require.NoError(t, f.Install(ctx, "codex", "1", nil))
	_, err = f.Verify(ctx, "codex")
	require.NoError(t, err)
	assert.Equal(t, []string{"2.0.0"}, f.leftovers(t))
}

// A failed or stopped install leaves what was there and nothing of its own.
func TestInstallFailures(t *testing.T) {
	stopped, stop := context.WithCancel(context.Background())
	stop()
	tests := map[string]struct {
		change func(f *fixture)
		ctx    context.Context
		want   string
	}{
		"missing download": {change: func(f *fixture) { delete(f.server.files, "/b/-/b.tgz") }, want: "404"},
		"other content":    {change: func(f *fixture) { f.server.files["/b/-/b.tgz"] = []byte("other") }, want: "checksum mismatch"},
		"other tree": {change: func(f *fixture) {
			p := f.platform()
			p.Tree = strings.Repeat("0", 64)
			f.catalog.Agents[0].Install.Platforms[f.Installer.platform] = p
		}, want: "changed"},
		"no space": {change: func(f *fixture) { f.freeSpace = func(string) (uint64, error) { return megabyte, nil } }, want: "not enough free space"},
		"stopped":  {change: func(*fixture) {}, ctx: stopped, want: "canceled"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			previous := filepath.Join(f.agentDir("codex"), "1.0.0")
			require.NoError(t, os.MkdirAll(previous, 0o755))
			tt.change(f)
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			require.ErrorContains(t, f.Install(ctx, "codex", "1", nil), tt.want)
			assert.Equal(t, []string{"1.0.0"}, f.leftovers(t))
		})
	}
}

func TestInstallRefuses(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, agreement := range []string{"", "0", "2"} {
		require.ErrorIs(t, f.Install(ctx, "codex", agreement, nil), ErrAgreement)
	}
	require.Error(t, f.Install(ctx, "other", "1", nil))

	held := f.agent
	held.ID = "claude"
	f.catalog.Agents = append(f.catalog.Agents, held)
	require.ErrorIs(t, f.Install(ctx, "claude", "1", nil), ErrHeld)
	assert.NoDirExists(t, f.agentDir("claude"))

	f.Installer.platform = "plan9/386"
	require.ErrorIs(t, f.Install(ctx, "codex", "1", nil), ErrNotOffered)
}

// Nobody lifts the hold on Claude in passing: that is the maker's decision.
func TestClaudeIsHeld(t *testing.T) {
	reason, held := Held("claude")
	assert.True(t, held)
	assert.NotEmpty(t, reason)
}

func TestRemoveAndCleanUp(t *testing.T) {
	f := setup(t)
	old := filepath.Join(f.agentDir("codex"), "1.0.0")
	partial := filepath.Join(f.agentDir("codex"), "2.0.0"+partialMarker+"abc")
	require.NoError(t, os.MkdirAll(old, 0o755))
	require.NoError(t, os.MkdirAll(partial, 0o755))

	// The old version stays while the new one is not there.
	require.NoError(t, f.CleanUp())
	assert.Equal(t, []string{"1.0.0"}, f.leftovers(t))

	require.NoError(t, f.Install(context.Background(), "codex", "1", nil))
	require.NoError(t, f.CleanUp())
	assert.Equal(t, []string{"2.0.0"}, f.leftovers(t))

	unused := filepath.Join(f.runtimeDir, nodeDir, "1.0.0")
	require.NoError(t, os.MkdirAll(unused, 0o755))
	require.NoError(t, f.CleanUp())
	assert.NoDirExists(t, unused)
	assert.DirExists(t, filepath.Join(f.runtimeDir, nodeDir, "26.0.0"))

	require.Error(t, f.Remove(".."))
	require.NoError(t, f.Remove("codex"))
	assert.NoDirExists(t, f.agentDir("codex"))
	assert.DirExists(t, filepath.Join(f.runtimeDir, nodeDir))
}

func TestUnpackRefuses(t *testing.T) {
	file := func(name string) entry { return entry{name: name, body: "x"} }
	tests := map[string][]entry{
		"above":           {file("package/../../x")},
		"above, plain":    {file("../x")},
		"absolute":        {file("/x")},
		"symbolic link":   {{name: "package/l", kind: tar.TypeSymlink}},
		"hard link":       {{name: "package/l", kind: tar.TypeLink}},
		"pipe":            {{name: "package/p", kind: tar.TypeFifo}},
		"device name":     {file("package/nul")},
		"device with end": {file("package/com1.js")},
		"backslash":       {file(`package/a\..\b`)},
		"stream":          {file("package/a:b")},
		"trailing dot":    {file("package/a.")},
		"same file twice": {file("package/a"), file("package/a")},
		"case":            {file("package/a"), file("package/A")},
		"case of folder":  {file("package/d/a"), file("package/D/b")},
		"file as folder":  {file("package/a"), file("package/a/b")},
		"too many files":  {file("package/1"), file("package/2"), file("package/3"), file("package/4")},
		"too large":       {{name: "package/a", body: strings.Repeat("x", 101)}},
	}
	for name, entries := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, "a")
			require.NoError(t, os.WriteFile(archive, tgz(t, entries...), 0o600))
			u := newUnpacker(filepath.Join(dir, "root"), limits{files: 3, bytes: 100})
			require.Error(t, u.archive(context.Background(), archive, "a.tgz", "", true))
			assert.NoFileExists(t, filepath.Join(dir, "x"))
		})
	}
}

func TestUnpackZip(t *testing.T) {
	var buffer bytes.Buffer
	w := zip.NewWriter(&buffer)
	for _, name := range []string{"bin/", "bin/agent.exe"} {
		out, err := w.Create(name)
		require.NoError(t, err)
		if !strings.HasSuffix(name, "/") {
			_, err = out.Write([]byte("program"))
			require.NoError(t, err)
		}
	}
	require.NoError(t, w.Close())
	dir := t.TempDir()
	archive := filepath.Join(dir, "a")
	require.NoError(t, os.WriteFile(archive, buffer.Bytes(), 0o600))

	u := newUnpacker(filepath.Join(dir, "root"), defaultLimits)
	require.NoError(t, u.archive(context.Background(), archive, "https://github.com/x/agent.zip", "", false))
	assert.FileExists(t, filepath.Join(dir, "root", "bin", "agent.exe"))
	require.Error(t, u.archive(context.Background(), archive, "agent.rar", "", false))
}

func TestNodeFromAnArchive(t *testing.T) {
	data := tgz(t, entry{name: "node-v1/README", body: "no"}, entry{name: "node-v1/bin/node", body: "node"})
	content, err := Member(bytes.NewReader(data), "node-v1/bin/node")
	require.NoError(t, err)
	var got bytes.Buffer
	_, err = got.ReadFrom(content)
	require.NoError(t, err)
	assert.Equal(t, "node", got.String())

	_, err = Member(bytes.NewReader(data), "node-v1/bin/missing")
	assert.Error(t, err)
}

// State answers without reading the files, so that listing assistants is quick.
func TestStateAndSizes(t *testing.T) {
	f := setup(t)
	state := func() [3]bool {
		offered, current, any := f.State("codex")
		return [3]bool{offered, current, any}
	}
	assert.Equal(t, [3]bool{true, false, false}, state())

	// An unfinished install is nothing installed; an older version is.
	require.NoError(t, os.MkdirAll(filepath.Join(f.agentDir("codex"), "2.0.0"+partialMarker+"1"), 0o755))
	assert.Equal(t, [3]bool{true, false, false}, state())
	require.NoError(t, os.MkdirAll(filepath.Join(f.agentDir("codex"), "1.0.0"), 0o755))
	assert.Equal(t, [3]bool{true, false, true}, state())
	require.NoError(t, f.Install(context.Background(), "codex", "1", nil))
	assert.Equal(t, [3]bool{true, true, true}, state())

	downloadMB, diskMB, dir := f.Sizes("codex")
	assert.Equal(t, 1, downloadMB)
	assert.Equal(t, 1, diskMB)
	assert.Equal(t, filepath.Join(f.agentDir("codex"), "2.0.0"), dir)
	offered, _, _ := f.State("nobody")
	assert.False(t, offered)
}
