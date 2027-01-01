// Command agentcatalog writes internal/agent/catalog/catalog.json: it takes the
// hand-written parts of each agent from sources.json and adds the pins. Run it
// from the repository's root and review the whole difference before merging.
//
//	go run ./tools/agentcatalog
//
// It needs npm on the path, to resolve dependencies. No install script is run and
// no agent is started.
//
// Moving a pin, after changing the version in sources.json:
//
//  1. Run this command and review the difference.
//  2. Try the real program (see internal/agent/conformance), on a computer with
//     nothing of worth, and then set lockdown.checkedUpTo.
//  3. Measure what it still sends its maker: run that check with HTTPS_PROXY set
//     to a local proxy that records every host and passes on only the download
//     hosts. Compare the counts with the last change of the pin, look up the
//     agent's reporting settings in the new release, and update
//     lockdown.stillSends with its readIn.
package main

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/agent/catalogbuild"
	"cullsnap/internal/agent/install"
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// sources is the hand-written input.
type sources struct {
	Node      string          `json:"node"`
	Platforms []string        `json:"platforms"`
	Agents    []catalog.Agent `json:"agents"`
	// Packages names each agent's npm package by its id.
	Packages map[string]string `json:"packages"`
}

const (
	registry    = "https://registry.npmjs.org"
	nodeSite    = "https://nodejs.org/dist"
	maxDownload = 600 << 20
)

type builder struct {
	ctx    context.Context
	work   string // downloads, kept for the whole run
	now    time.Time
	keys   []catalogbuild.Key
	seen   map[string]*registryPackage
	npm    string
	client *http.Client
}

type registryPackage struct {
	Time     map[string]time.Time `json:"time"`
	Versions map[string]struct {
		Dist struct {
			Integrity  string                   `json:"integrity"`
			Signatures []catalogbuild.Signature `json:"signatures"`
		} `json:"dist"`
	} `json:"versions"`
}

func main() {
	in := flag.String("sources", "tools/agentcatalog/sources.json", "the hand-written parts")
	out := flag.String("out", "internal/agent/catalog/catalog.json", "the catalog to write")
	flag.Parse()
	if err := run(context.Background(), *in, *out); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, in, out string) (err error) {
	data, err := os.ReadFile(in)
	if err != nil {
		return fmt.Errorf("failed to read the sources: %w", err)
	}
	var src sources
	if err := json.Unmarshal(data, &src); err != nil {
		return fmt.Errorf("failed to read the sources: %w", err)
	}
	work, err := os.MkdirTemp("", "agentcatalog")
	if err != nil {
		return fmt.Errorf("failed to create a work folder: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	if err := logger.Init(filepath.Join(work, "tool.log")); err != nil {
		return fmt.Errorf("failed to start the log: %w", err)
	}
	npm, err := exec.LookPath("npm")
	if err != nil {
		return fmt.Errorf("npm is needed to resolve dependencies: %w", err)
	}
	b := &builder{ctx: ctx, work: work, now: time.Now(), seen: map[string]*registryPackage{}, npm: npm, client: http.DefaultClient}
	var keys struct {
		Keys []catalogbuild.Key `json:"keys"`
	}
	if err := b.get(registry+"/-/npm/v1/keys", &keys); err != nil {
		return err
	}
	b.keys = keys.Keys

	result := catalog.Catalog{Nodes: map[string]map[string]catalog.File{src.Node: {}}, Agents: src.Agents}
	for _, platform := range src.Platforms {
		log.Printf("Node %s for %s", src.Node, platform)
		file, err := b.node(src.Node, platform)
		if err != nil {
			return err
		}
		result.Nodes[src.Node][platform] = file
	}
	for i := range result.Agents {
		agent := &result.Agents[i]
		if err := b.agent(agent, src.Packages[agent.ID], src.Node, src.Platforms); err != nil {
			return fmt.Errorf("agent %s: %w", agent.ID, err)
		}
	}

	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode the catalog: %w", err)
	}
	if _, err := catalog.Parse(encoded); err != nil {
		return err
	}
	if err := os.WriteFile(out, append(encoded, '\n'), 0o644); err != nil { // #nosec G306 -- a source file of the repository
		return fmt.Errorf("failed to write the catalog: %w", err)
	}
	return nil
}

// node pins the Node program of one platform, taken from an archive whose digest
// nodejs.org publishes beside it.
func (b *builder) node(version, platform string) (catalog.File, error) {
	base := nodeSite + "/v" + version + "/"
	name, member := "", ""
	goos, goarch, _ := strings.Cut(platform, "/")
	cpu := map[string]string{"amd64": "x64", "arm64": "arm64"}[goarch]
	if goos == "windows" {
		name = "win-" + cpu + "/node.exe"
	} else {
		folder := "node-v" + version + "-" + goos + "-" + cpu
		name, member = folder+".tar.gz", folder+"/bin/node"
	}

	sums, err := b.text(base + "SHASUMS256.txt")
	if err != nil {
		return catalog.File{}, err
	}
	digest := ""
	for _, line := range strings.Split(sums, "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == name {
			digest = fields[0]
		}
	}
	download := filepath.Join(b.work, "node-"+goos+"-"+cpu)
	if err := provision.ToFile(b.ctx, b.client, download, provision.Download{
		URL: base + name, Digest: digest, Hash: sha256.New, Limit: maxDownload,
	}); err != nil {
		return catalog.File{}, err
	}
	f, err := os.Open(download)
	if err != nil {
		return catalog.File{}, fmt.Errorf("failed to open %s: %w", name, err)
	}
	defer f.Close() //nolint:errcheck // read-only file
	program, err := install.Member(f, member)
	if err != nil {
		return catalog.File{}, err
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, program); err != nil {
		return catalog.File{}, fmt.Errorf("failed to read Node from %s: %w", name, err)
	}
	return catalog.File{URL: base + name, Member: member, SHA256: hex.EncodeToString(sum.Sum(nil))}, nil
}

// agent resolves, checks and hashes the agent's packages for every platform.
func (b *builder) agent(agent *catalog.Agent, name, node string, platforms []string) error {
	version := agent.Install.Version
	published, err := b.check(name, version, "")
	if err != nil {
		return err
	}
	locked, err := b.resolve(name, version)
	if err != nil {
		return err
	}
	agent.Install.Kind, agent.Install.Node = catalog.KindNPM, node
	agent.Install.Published = published.UTC().Format(time.DateOnly)
	agent.Install.Platforms = map[string]catalog.Platform{}
	for _, platform := range platforms {
		selected, err := catalogbuild.For(locked, platform)
		if err != nil {
			return err
		}
		log.Printf("%s %s for %s: %d packages", agent.ID, version, platform, len(selected))
		pinned, root, err := b.platform(selected)
		if err != nil {
			return fmt.Errorf("%s: %w", platform, err)
		}
		agent.Install.Platforms[platform] = pinned
		licence := filepath.Join(root, filepath.FromSlash(agent.Agreement.LicenseFile))
		text, err := os.ReadFile(licence)
		if err != nil {
			return fmt.Errorf("failed to read the licence: %w", err)
		}
		agent.Agreement.Text = string(text)
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(agent.Launch.Entry))); err != nil {
			return fmt.Errorf("the program to start is missing: %w", err)
		}
		if err := os.RemoveAll(root); err != nil {
			return fmt.Errorf("failed to remove the unpacked packages: %w", err)
		}
	}
	return nil
}

// platform downloads, unpacks and hashes what one system installs. It returns
// the unpacked folder too.
func (b *builder) platform(selected []catalogbuild.Locked) (catalog.Platform, string, error) {
	var pinned catalog.Platform
	var files []string
	var size int64
	for i := range selected {
		p := &selected[i]
		if _, err := b.check(p.PackageName(), p.Version, p.Integrity); err != nil {
			return pinned, "", err
		}
		digest, err := catalogbuild.Digest(p.Integrity)
		if err != nil {
			return pinned, "", err
		}
		file := filepath.Join(b.work, digest[:40])
		if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
			if err := provision.ToFile(b.ctx, b.client, file, provision.Download{
				URL: p.Resolved, Digest: digest, Hash: sha512.New, Limit: maxDownload,
			}); err != nil {
				return pinned, "", err
			}
		}
		info, err := os.Stat(file)
		if err != nil {
			return pinned, "", fmt.Errorf("failed to read the download: %w", err)
		}
		size += info.Size()
		files = append(files, file)
		pinned.Packages = append(pinned.Packages, catalog.Package{Path: p.Path, URL: p.Resolved, SHA512: digest})
	}
	root, err := os.MkdirTemp(b.work, "tree")
	if err != nil {
		return pinned, "", fmt.Errorf("failed to create a folder: %w", err)
	}
	if err := install.Unpack(b.ctx, root, catalog.KindNPM, pinned.Packages, files); err != nil {
		return pinned, "", err
	}
	if pinned.Tree, err = install.TreeHash(b.ctx, root); err != nil {
		return pinned, "", err
	}
	var disk int64
	err = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		disk += info.Size()
		return nil
	})
	if err != nil {
		return pinned, "", fmt.Errorf("failed to measure the agent: %w", err)
	}
	pinned.DownloadMB, pinned.DiskMB = int((size+1<<20-1)>>20), int((disk+1<<20-1)>>20)
	return pinned, root, nil
}

// check asks the registry about one package version: its age, and, when an
// integrity value is given, the registry's signature of exactly that.
func (b *builder) check(name, version, integrity string) (time.Time, error) {
	known, ok := b.seen[name]
	if !ok {
		known = &registryPackage{}
		if err := b.get(registry+"/"+url.PathEscape(name), known); err != nil {
			return time.Time{}, err
		}
		b.seen[name] = known
	}
	published := known.Time[version]
	if err := catalogbuild.CheckAge(name, version, published, b.now); err != nil {
		return time.Time{}, err
	}
	if integrity == "" {
		return published, nil
	}
	dist := known.Versions[version].Dist
	if dist.Integrity != integrity {
		return time.Time{}, fmt.Errorf("the registry has another digest for %s@%s than the lock file", name, version)
	}
	return published, catalogbuild.CheckSignature(b.keys, dist.Signatures, name, version, integrity)
}

// resolve lets npm work out the dependencies, as of the youngest age allowed.
func (b *builder) resolve(name, version string) ([]catalogbuild.Locked, error) {
	dir, err := os.MkdirTemp(b.work, "lock")
	if err != nil {
		return nil, fmt.Errorf("failed to create a folder: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o600); err != nil {
		return nil, fmt.Errorf("failed to write package.json: %w", err)
	}
	cmd := exec.CommandContext(b.ctx, b.npm, "install", name+"@"+version, "--package-lock-only", "--ignore-scripts",
		"--before="+b.now.Add(-catalogbuild.MinimumAge).UTC().Format(time.RFC3339),
		"--registry="+registry+"/", "--no-audit", "--no-fund")
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("npm failed: %w: %s", err, output)
	}
	lock, err := os.ReadFile(filepath.Join(dir, "package-lock.json"))
	if err != nil {
		return nil, fmt.Errorf("failed to read the lock file: %w", err)
	}
	return catalogbuild.ParseLock(lock)
}

func (b *builder) text(address string) (string, error) {
	req, err := http.NewRequestWithContext(b.ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("failed to create a request: %w", err)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch %s: %w", address, err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to fetch %s: %s", address, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 100<<20))
	if err != nil {
		return "", fmt.Errorf("failed to read %s: %w", address, err)
	}
	return string(data), nil
}

func (b *builder) get(address string, into any) error {
	data, err := b.text(address)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(data), into); err != nil {
		return fmt.Errorf("failed to read %s: %w", address, err)
	}
	return nil
}
