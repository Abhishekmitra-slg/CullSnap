// Package install puts the pinned version of an agent on the computer and checks,
// before every start, that it is still exactly that.
//
// It keeps the rule that no downloaded file is run without having matched a pinned
// hash: every download is checked before it is unpacked, no install script is run,
// and the whole folder is checked by one hash again before each start.
package install

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"cullsnap/internal/agent/catalog"
	"cullsnap/internal/logger"
	"cullsnap/internal/provision"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v3/disk"
	"golang.org/x/sync/errgroup"
)

// heldInstalls are the agents CullSnap may not install yet, with the reason. The
// list is part of the program and not of the catalog, so that a catalog that
// arrives later can never lift it.
var heldInstalls = map[string]string{
	"claude": "Anthropic's terms ask the maker of a product that installs Claude Code to agree to them first, which has not been settled",
}

var (
	// ErrHeld reports an agent that CullSnap does not install.
	ErrHeld = errors.New("CullSnap can't install this agent for you")
	// ErrAgreement reports an install without the current agreement.
	ErrAgreement = errors.New("the agent's current agreement has not been accepted")
	// ErrNotOffered reports a system without a pinned version.
	ErrNotOffered = errors.New("CullSnap can't install this agent on this system")
	// ErrNotInstalled reports an agent whose files are not there.
	ErrNotInstalled = errors.New("the agent is not installed")
	// ErrChanged reports installed files that are not the pinned ones.
	ErrChanged = errors.New("the agent's files have changed since it was installed")
)

const (
	agentsDir     = "agents"
	nodeDir       = "node"
	partialMarker = ".partial-"
	parallel      = 6
	// maxDownload bounds one package or archive.
	maxDownload = 600 << 20
	megabyte    = 1 << 20
	// packageTimeout lets a large agent arrive over a slow line. A download that
	// stops receiving is ended far sooner, and the person can stop the install.
	packageTimeout = time.Hour
)

// Installer installs agents below the runtime folder. Its methods can be called
// from several goroutines.
type Installer struct {
	catalog    *catalog.Catalog
	runtimeDir string
	platform   string
	client     *http.Client
	freeSpace  func(dir string) (uint64, error)
	limits     limits

	// mu lets one install, removal or clean-up run at a time.
	mu sync.Mutex
}

// New returns an installer for this system.
func New(c *catalog.Catalog, runtimeDir string) *Installer {
	return &Installer{
		catalog:    c,
		runtimeDir: runtimeDir,
		platform:   runtime.GOOS + "/" + runtime.GOARCH,
		client:     http.DefaultClient,
		limits:     defaultLimits,
		freeSpace: func(dir string) (uint64, error) {
			usage, err := disk.Usage(dir)
			if err != nil {
				return 0, fmt.Errorf("failed to read the free space: %w", err)
			}
			return usage.Free, nil
		},
	}
}

// Held reports why CullSnap does not install the agent, and whether it is held.
func Held(id string) (reason string, held bool) {
	reason, held = heldInstalls[id]
	return reason, held
}

// Program is how a verified agent is started.
type Program struct {
	Path string
	Args []string
	// Dir is the agent's folder.
	Dir     string
	Version string
}

// Install puts the pinned version of the agent in place. agreement is the version
// of the agreement the person accepted. progress, if set, is told the bytes
// downloaded so far and the bytes expected. A failed or stopped install leaves
// whatever was installed before.
func (in *Installer) Install(ctx context.Context, id, agreement string, progress func(done, total int64)) error {
	agent, ok := in.catalog.Agent(id)
	if !ok {
		return fmt.Errorf("unknown agent %q", id)
	}
	if reason, held := Held(id); held {
		return fmt.Errorf("%w: %s", ErrHeld, reason)
	}
	if agreement == "" || agreement != agent.Agreement.Version {
		return ErrAgreement
	}
	pinned, ok := agent.Install.Platforms[in.platform]
	if !ok {
		return ErrNotOffered
	}

	in.mu.Lock()
	defer in.mu.Unlock()

	if err := in.checkSpace(pinned); err != nil {
		return err
	}
	if agent.Install.Kind == catalog.KindNPM {
		if err := in.ensureNode(ctx, agent.Install.Node); err != nil {
			return err
		}
	}
	target := in.versionDir(agent)
	if err := in.verifyTree(ctx, target, pinned.Tree); err == nil {
		logger.Log.Debug("agent: already installed", slog.String("agent", id), slog.String("version", agent.Install.Version))
		return nil
	}

	logger.Log.Info("agent: installing", slog.String("agent", id), slog.String("version", agent.Install.Version))
	staging, err := newStaging(target)
	if err != nil {
		return err
	}
	defer removeAll(staging)

	if err := in.fill(ctx, staging, agent.Install.Kind, pinned, progress); err != nil {
		return err
	}
	if err := in.verifyTree(ctx, staging, pinned.Tree); err != nil {
		return err
	}
	return replace(staging, target)
}

// fill downloads and unpacks the packages into staging.
func (in *Installer) fill(ctx context.Context, staging string, kind catalog.Kind, pinned catalog.Platform, progress func(done, total int64)) error {
	// The downloads go beside the folder, so that they are not part of its hash.
	downloads, err := newStaging(staging + "-downloads")
	if err != nil {
		return err
	}
	defer removeAll(downloads)

	var mu sync.Mutex
	var done int64
	total := int64(pinned.DownloadMB) * megabyte
	received := func(n int) {
		if progress == nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		done += int64(n)
		progress(min(done, total), total)
	}

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(parallel)
	for i, pkg := range pinned.Packages {
		group.Go(func() error {
			digest, newHash := pkg.SHA256, sha256.New
			if kind == catalog.KindNPM {
				digest, newHash = pkg.SHA512, sha512.New
			}
			return provision.ToFile(groupCtx, in.client, filepath.Join(downloads, fmt.Sprint(i)), provision.Download{
				URL: pkg.URL, Digest: digest, Hash: newHash, Limit: maxDownload, Received: received, Timeout: packageTimeout,
			})
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}

	// One after the other, in the catalog's order, after all were checked.
	files := make([]string, len(pinned.Packages))
	for i := range files {
		files[i] = filepath.Join(downloads, fmt.Sprint(i))
	}
	return unpackAll(ctx, newUnpacker(staging, in.limits), kind, pinned.Packages, files, removeAll)
}

// Unpack writes the downloaded packages into the empty folder root, as an install
// does. The tool that builds the catalog uses it, so that the digest it pins is of
// exactly the folder an install produces. files[i] is the download of packages[i].
func Unpack(ctx context.Context, root string, kind catalog.Kind, packages []catalog.Package, files []string) error {
	return unpackAll(ctx, newUnpacker(root, defaultLimits), kind, packages, files, func(string) {})
}

func unpackAll(ctx context.Context, u *unpacker, kind catalog.Kind, packages []catalog.Package, files []string, done func(file string)) error {
	for i, pkg := range packages {
		if err := u.archive(ctx, files[i], pkg.URL, pkg.Path, kind == catalog.KindNPM); err != nil {
			return fmt.Errorf("failed to unpack %s: %w", pkg.URL, err)
		}
		done(files[i]) // an install frees the space as it goes
	}
	return nil
}

func (in *Installer) checkSpace(pinned catalog.Platform) error {
	dir := in.runtimeDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create %s: %w", dir, err)
	}
	free, err := in.freeSpace(dir)
	if err != nil {
		return err
	}
	need := 2 * uint64(max(pinned.DiskMB, 0)) * megabyte
	if free < need {
		return fmt.Errorf("not enough free space: the install needs %d MB and %d MB are free", need/megabyte, free/megabyte)
	}
	return nil
}

// State says what of the agent is on this computer, without reading its files:
// whether CullSnap can install it here, whether the pinned version's folder is
// there, and whether any version is. Verify is what tells whether the files are
// the pinned ones.
func (in *Installer) State(id string) (offered, current, any bool) {
	agent, ok := in.catalog.Agent(id)
	if !ok {
		return false, false, false
	}
	_, offered = agent.Install.Platforms[in.platform]
	entries, err := os.ReadDir(in.agentDir(id))
	if err != nil {
		return offered, false, false
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), partialMarker) {
			continue
		}
		any = true
		current = current || entry.Name() == agent.Install.Version
	}
	return offered, current, any
}

// Sizes returns what installing the agent here takes, and where it goes.
func (in *Installer) Sizes(id string) (downloadMB, diskMB int, dir string) {
	agent, ok := in.catalog.Agent(id)
	if !ok {
		return 0, 0, ""
	}
	pinned := agent.Install.Platforms[in.platform]
	return pinned.DownloadMB, pinned.DiskMB, in.versionDir(agent)
}

// Verify checks the installed files and says how to start them. It must be called
// before every start.
func (in *Installer) Verify(ctx context.Context, id string) (Program, error) {
	agent, ok := in.catalog.Agent(id)
	if !ok {
		return Program{}, fmt.Errorf("unknown agent %q", id)
	}
	pinned, ok := agent.Install.Platforms[in.platform]
	if !ok {
		return Program{}, ErrNotOffered
	}
	dir := in.versionDir(agent)
	if err := in.verifyTree(ctx, dir, pinned.Tree); err != nil {
		return Program{}, err
	}
	entry := filepath.Join(dir, filepath.FromSlash(agent.Launch.Entry))
	// A copy, so that a caller can't change the catalog's arguments.
	program := Program{Path: entry, Args: slices.Clone(agent.Launch.Args), Dir: dir, Version: agent.Install.Version}
	if agent.Install.Kind == catalog.KindNPM {
		node, file, err := in.node(agent.Install.Node)
		if err != nil {
			return Program{}, err
		}
		if err := provision.Verify(node, file.SHA256); err != nil {
			return Program{}, fmt.Errorf("%w: %w", ErrChanged, err)
		}
		program.Path = node
		program.Args = append([]string{entry}, agent.Launch.Args...)
	}
	return program, nil
}

func (in *Installer) verifyTree(ctx context.Context, dir, want string) error {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return ErrNotInstalled
	}
	got, err := TreeHash(ctx, dir)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %w", ErrChanged, err)
	}
	if got != want {
		return fmt.Errorf("%w (%s)", ErrChanged, filepath.Base(dir))
	}
	return nil
}

func (in *Installer) agentDir(id string) string {
	return filepath.Join(in.runtimeDir, agentsDir, id)
}

func (in *Installer) versionDir(agent catalog.Agent) string {
	return filepath.Join(in.agentDir(agent.ID), agent.Install.Version)
}

// node returns where the pinned Node program of the version is kept.
func (in *Installer) node(version string) (string, catalog.File, error) {
	file, ok := in.catalog.Nodes[version][in.platform]
	if !ok {
		return "", catalog.File{}, ErrNotOffered
	}
	name := "node"
	if strings.HasPrefix(in.platform, "windows/") {
		name = "node.exe"
	}
	return filepath.Join(in.runtimeDir, nodeDir, version, name), file, nil
}

func (in *Installer) ensureNode(ctx context.Context, version string) error {
	target, file, err := in.node(version)
	if err != nil {
		return err
	}
	err = provision.Ensure(ctx, target, provision.Binary{
		URL:    file.URL,
		SHA256: file.SHA256,
		Unpack: func(archive io.Reader) (io.Reader, error) { return Member(archive, file.Member) },
	})
	if err != nil {
		return fmt.Errorf("failed to install Node: %w", err)
	}
	return nil
}

// Member returns one file of a .tar.gz, or the download itself when no file is named.
func Member(download io.Reader, name string) (io.Reader, error) {
	if name == "" {
		return download, nil
	}
	gz, err := gzip.NewReader(download)
	if err != nil {
		return nil, fmt.Errorf("failed to read the archive: %w", err)
	}
	archive := tar.NewReader(gz)
	for {
		header, err := archive.Next()
		if err != nil {
			return nil, fmt.Errorf("failed to find %s in the archive: %w", name, err)
		}
		if header.Name == name && header.Typeflag == tar.TypeReg {
			return archive, nil
		}
	}
}

// Remove deletes all versions of the agent and nothing else. The agent's own data
// elsewhere stays.
func (in *Installer) Remove(id string) error {
	if _, ok := in.catalog.Agent(id); !ok {
		return fmt.Errorf("unknown agent %q", id)
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if err := os.RemoveAll(in.agentDir(id)); err != nil {
		return fmt.Errorf("failed to remove the agent: %w", err)
	}
	logger.Log.Info("agent: removed", slog.String("agent", id))
	return nil
}

// CleanUp removes what unfinished installs left behind, versions of agents that
// the catalog no longer pins once the pinned one is in place, and Node versions
// it no longer names. It must not be called while an agent runs.
func (in *Installer) CleanUp() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	var errs []error
	for i := range in.catalog.Agents {
		agent := &in.catalog.Agents[i]
		entries, err := os.ReadDir(in.agentDir(agent.ID))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to list %s: %w", agent.ID, err))
			continue
		}
		_, err = os.Lstat(in.versionDir(*agent))
		current := err == nil
		for _, entry := range entries {
			old := current && entry.Name() != agent.Install.Version
			if !old && !strings.Contains(entry.Name(), partialMarker) {
				continue
			}
			dir := filepath.Join(in.agentDir(agent.ID), entry.Name())
			logger.Log.Debug("agent: removing an old folder", slog.String("path", dir))
			if err := os.RemoveAll(dir); err != nil {
				errs = append(errs, fmt.Errorf("failed to remove %s: %w", dir, err))
			}
		}
	}
	errs = append(errs, in.removeOldNodes())
	return errors.Join(errs...)
}

// removeOldNodes deletes the Node versions that no entry of the catalog uses. An
// agent still installed for an earlier pin is replaced with its new Node.
func (in *Installer) removeOldNodes() error {
	entries, err := os.ReadDir(filepath.Join(in.runtimeDir, nodeDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to list the installed Node versions: %w", err)
	}
	var errs []error
	for _, entry := range entries {
		if _, named := in.catalog.Nodes[entry.Name()]; named {
			continue
		}
		dir := filepath.Join(in.runtimeDir, nodeDir, entry.Name())
		logger.Log.Debug("agent: removing an old Node", slog.String("path", dir))
		if err := os.RemoveAll(dir); err != nil {
			errs = append(errs, fmt.Errorf("failed to remove %s: %w", dir, err))
		}
	}
	return errors.Join(errs...)
}

// newStaging creates an empty folder beside target.
func newStaging(target string) (string, error) {
	random := make([]byte, 6)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("failed to name a folder: %w", err)
	}
	dir := target + partialMarker + hex.EncodeToString(random)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create a folder for the install: %w", err)
	}
	return dir, nil
}

// replace moves staging to target, keeping what was at target until that worked.
func replace(staging, target string) error {
	aside := staging + "-old"
	err := os.Rename(target, aside)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		aside = ""
	case err != nil:
		return fmt.Errorf("failed to set the previous install aside: %w", err)
	}
	if err := os.Rename(staging, target); err != nil {
		if aside != "" {
			err = errors.Join(err, os.Rename(aside, target))
		}
		return fmt.Errorf("failed to move the install into place: %w", err)
	}
	if aside != "" {
		removeAll(aside)
	}
	return nil
}

// removeAll is for folders nothing needs; what stays is removed by CleanUp.
func removeAll(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		logger.Log.Warn("agent: failed to remove a temporary folder", slog.String("path", dir), slog.Any("error", err))
	}
}
