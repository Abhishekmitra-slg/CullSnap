// Package catalog describes the agents CullSnap knows: where their pinned files
// come from, how they are started, and how their own tools are switched off.
//
// The catalog is data, so that it can be built by a tool and reviewed as a whole.
// Everything in it ends up in a path, an address or a command, so Parse refuses a
// catalog in which any of those could reach further than intended.
package catalog

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Kind says how an agent is installed.
type Kind string

const (
	// KindArchive is one archive with one SHA-256.
	KindArchive Kind = "archive"
	// KindNPM is a fixed list of packages from the npm registry, run by Node.
	KindNPM Kind = "npm"
)

// downloadHosts are the only places CullSnap installs anything of an agent from.
var downloadHosts = []string{"registry.npmjs.org", "nodejs.org", "github.com"}

// platforms are the systems an entry can be installed on, as GOOS/GOARCH.
var platforms = []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"}

var (
	// safeName matches ids and versions, which become folder names.
	safeName  = regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]{0,63}$`)
	shortName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
)

// Catalog is all agents and the Node versions they need.
type Catalog struct {
	// Nodes holds the pinned Node program by version and platform.
	Nodes  map[string]map[string]File `json:"nodes,omitempty"`
	Agents []Agent                    `json:"agents"`
}

// File is one file taken from an archive.
type File struct {
	URL string `json:"url"`
	// Member is the file's path inside the archive, a .tar.gz. It is empty when
	// the address is the file itself, as for Node on Windows.
	Member string `json:"member,omitempty"`
	// SHA256 is the digest of the unpacked file.
	SHA256 string `json:"sha256"`
}

// Agent is one entry.
type Agent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Publisher string `json:"publisher"`
	// SendsTo is the company that receives what the agent sees. It is empty
	// where the person chooses the service inside the agent. The sentence about
	// where photos go is made from it.
	SendsTo   string    `json:"sendsTo,omitempty"`
	License   string    `json:"license"`
	Agreement Agreement `json:"agreement"`
	Manual    Manual    `json:"manual"`
	Find      Find      `json:"find"`
	Install   Install   `json:"install"`
	Launch    Launch    `json:"launch"`
	Lockdown  Lockdown  `json:"lockdown"`
	SignIn    SignIn    `json:"signIn"`
}

// Agreement is what a person accepts before CullSnap installs an agent.
type Agreement struct {
	// Version changes when the person has to be asked again.
	Version string `json:"version"`
	// LicenseFile is where the licence lies in the installed folder, and Text
	// that licence, carried along so it can be read before any download.
	LicenseFile string `json:"licenseFile"`
	Text        string `json:"text"`
	Summary     string `json:"summary"`
	Links       []Link `json:"links"`
}

// Link points to terms on the vendor's website.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Manual is how a person installs the agent themselves. CullSnap never runs it.
type Manual struct {
	Command string `json:"command"`
	Needs   string `json:"needs,omitempty"`
}

// Find is how an agent already on the computer is recognised.
type Find struct {
	Commands   []string `json:"commands"`
	MinVersion string   `json:"minVersion,omitempty"`
}

// Install is the pinned version of an agent.
type Install struct {
	Version   string              `json:"version"`
	Published string              `json:"published"`
	Kind      Kind                `json:"kind"`
	Node      string              `json:"node,omitempty"`
	Platforms map[string]Platform `json:"platforms"`
}

// Platform is what is installed on one system.
type Platform struct {
	// Packages are unpacked into the folder; an archive entry has exactly one.
	Packages []Package `json:"packages"`
	// Tree is the digest of the whole installed folder.
	Tree       string `json:"tree"`
	DownloadMB int    `json:"downloadMB"`
	DiskMB     int    `json:"diskMB"`
}

// Package is one download.
type Package struct {
	// Path is the folder below the agent's folder that it is unpacked into;
	// empty means the agent's folder itself.
	Path string `json:"path,omitempty"`
	URL  string `json:"url"`
	// SHA512 (npm) or SHA256 (archives) is the digest of the download.
	SHA512 string `json:"sha512,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

// HomeToken stands, in a launch's arguments and variables, for the folder
// CullSnap keeps for the agent, where the files of its lockdown are written.
const HomeToken = "{home}"

// Launch is how the installed agent is started.
type Launch struct {
	// Entry is the program, or for npm agents the script Node runs.
	Entry string            `json:"entry"`
	Args  []string          `json:"args,omitempty"`
	Env   map[string]string `json:"env,omitempty"`
	// PassEnv names variables of the person's that the agent gets.
	PassEnv []string `json:"passEnv,omitempty"`
}

// Lockdown switches off the agent's own tools.
type Lockdown struct {
	// Recognise names how the agent says that a call is one of CullSnap's tools:
	// "claude", "gemini" or "codex". Without it nothing is recognised, and every
	// permission the agent asks for is refused.
	Recognise   string            `json:"recognise,omitempty"`
	Mode        string            `json:"mode,omitempty"`
	SessionMeta map[string]any    `json:"sessionMeta,omitempty"`
	Files       map[string]string `json:"files,omitempty"`
	// OwnTools are the agent's tools that stay on and are known to be harmless.
	OwnTools    []string `json:"ownTools,omitempty"`
	CheckedUpTo string   `json:"checkedUpTo,omitempty"`
	// CanStill says what the agent's program can do although its own tools are
	// switched off. The setup sheet shows it.
	CanStill string `json:"canStill,omitempty"`
	// StillSends is what the agent sends its maker although CullSnap switched
	// its reports off. The setup screen shows it, because the person decides
	// whether to use the agent.
	StillSends *Notice `json:"stillSends,omitempty"`
}

// Notice is a text for the person about one release of an agent.
type Notice struct {
	Text string `json:"text"`
	// ReadIn is the release it was read in. A new pin means looking again.
	ReadIn string `json:"readIn"`
}

// SignIn is how a person signs in to the agent's service.
type SignIn struct {
	Kind string `json:"kind"` // "agent", "terminal" or "env"
	// AuthMethods are the only sign-in methods offered, whatever else the agent lists.
	AuthMethods []string `json:"authMethods,omitempty"`
	// KeyVariable names the variable that holds the API key, for the kind "env".
	KeyVariable string `json:"keyVariable,omitempty"`
	Terminal    string `json:"terminal,omitempty"`
}

// Parse reads and checks a catalog.
func Parse(data []byte) (*Catalog, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var c Catalog
	if err := decoder.Decode(&c); err != nil {
		return nil, fmt.Errorf("failed to read the catalog of agents: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("the catalog of agents has data after its end")
	}
	if err := c.check(); err != nil {
		return nil, fmt.Errorf("the catalog of agents is not usable: %w", err)
	}
	return &c, nil
}

// Agent returns the entry with the id.
func (c *Catalog) Agent(id string) (Agent, bool) {
	i := slices.IndexFunc(c.Agents, func(a Agent) bool { return a.ID == id })
	if i < 0 {
		return Agent{}, false
	}
	return c.Agents[i], true
}

func (c *Catalog) check() error {
	var errs []error
	for version, byPlatform := range c.Nodes {
		if !safeName.MatchString(version) {
			errs = append(errs, fmt.Errorf("node version %q", version))
		}
		for platform, file := range byPlatform {
			if !slices.Contains(platforms, platform) {
				errs = append(errs, fmt.Errorf("node %s: unknown platform %q", version, platform))
			}
			errs = append(errs, checkDownload(file.URL), checkDigest(file.SHA256, 32))
			if file.Member != "" {
				errs = append(errs, checkPath(file.Member))
			}
		}
	}
	seen := map[string]bool{}
	for i := range c.Agents {
		a := &c.Agents[i]
		if seen[a.ID] {
			errs = append(errs, fmt.Errorf("agent %q is listed twice", a.ID))
		}
		seen[a.ID] = true
		if err := c.checkAgent(a); err != nil {
			errs = append(errs, fmt.Errorf("agent %q: %w", a.ID, err))
		}
	}
	return errors.Join(errs...)
}

func (c *Catalog) checkAgent(a *Agent) error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if !shortName.MatchString(a.ID) {
		fail("id is not a plain name")
	}
	if a.Name == "" || a.Publisher == "" || a.License == "" {
		fail("name, publisher or licence is missing")
	}
	if a.Agreement.Version == "" || a.Agreement.Summary == "" || a.Agreement.Text == "" {
		fail("the agreement needs a version, a sentence and the licence text")
	}
	for _, link := range a.Agreement.Links {
		if _, err := checkAddress(link.URL); err != nil || link.Title == "" {
			fail("terms link %q needs a title and an https address", link.URL)
		}
	}
	if a.Manual.Command == "" {
		fail("no command for installing it oneself")
	}
	switch a.SignIn.Kind {
	case "agent":
		if len(a.SignIn.AuthMethods) == 0 {
			fail("no sign-in method")
		}
	case "env":
		if a.SignIn.KeyVariable == "" || len(a.SignIn.AuthMethods) == 0 {
			fail("sign-in by key needs a variable and a method")
		}
	case "terminal":
		if a.SignIn.Terminal == "" {
			fail("no command for signing in")
		}
	default:
		fail("unknown kind of sign-in %q", a.SignIn.Kind)
	}
	if !slices.Contains([]string{"", "claude", "gemini", "codex"}, a.Lockdown.Recognise) {
		fail("unknown way to recognise CullSnap's tools %q", a.Lockdown.Recognise)
	}
	for name := range a.Lockdown.Files {
		errs = append(errs, checkPath(name))
	}
	errs = append(errs, checkPath(a.Launch.Entry))

	in := a.Install
	if !safeName.MatchString(in.Version) {
		fail("version %q", in.Version)
	}
	switch in.Kind {
	case KindNPM:
		if len(c.Nodes[in.Node]) == 0 {
			fail("no pinned Node %q", in.Node)
		}
	case KindArchive:
		if in.Node != "" {
			fail("an archive needs no Node")
		}
	default:
		fail("unknown kind %q", in.Kind)
	}
	for name, p := range in.Platforms {
		if !slices.Contains(platforms, name) {
			fail("unknown platform %q", name)
		}
		if in.Kind == KindNPM && c.Nodes[in.Node][name] == (File{}) {
			fail("%s: no Node for this platform", name)
		}
		errs = append(errs, checkPackages(in.Kind, p))
	}
	return errors.Join(errs...)
}

func checkPackages(kind Kind, p Platform) error {
	var errs []error
	if len(p.Packages) == 0 || (kind == KindArchive && len(p.Packages) != 1) {
		errs = append(errs, fmt.Errorf("%d packages for an entry of kind %q", len(p.Packages), kind))
	}
	errs = append(errs, checkDigest(p.Tree, 32))
	folders := map[string]bool{}
	for _, pkg := range p.Packages {
		errs = append(errs, checkDownload(pkg.URL))
		if pkg.Path != "" {
			errs = append(errs, checkPath(pkg.Path))
		}
		// Two packages in one folder would overwrite each other, also where
		// case is ignored.
		folder := strings.ToLower(pkg.Path)
		if folders[folder] {
			errs = append(errs, fmt.Errorf("two packages for the folder %q", pkg.Path))
		}
		folders[folder] = true

		digest, other, size := pkg.SHA256, pkg.SHA512, 32
		if kind == KindNPM {
			digest, other, size = pkg.SHA512, pkg.SHA256, 64
		}
		if other != "" {
			errs = append(errs, fmt.Errorf("%s: a digest of the wrong sort", pkg.URL))
		}
		errs = append(errs, checkDigest(digest, size))
	}
	return errors.Join(errs...)
}

func checkDigest(digest string, size int) error {
	raw, err := hex.DecodeString(digest)
	if err != nil || len(raw) != size || digest != strings.ToLower(digest) {
		return fmt.Errorf("%q is not a digest of %d bytes in lower-case hex", digest, size)
	}
	return nil
}

func checkAddress(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%q is not a plain https address", address)
	}
	return u, nil
}

func checkDownload(address string) error {
	u, err := checkAddress(address)
	if err != nil {
		return err
	}
	// The host with its port, so that no other port of an allowed host passes.
	if !slices.Contains(downloadHosts, u.Host) {
		return fmt.Errorf("%q is not on a host CullSnap installs from", address)
	}
	return nil
}

// checkPath accepts a relative path with forward slashes that stays inside its
// folder on every system.
func checkPath(name string) error {
	if name == "" || name != path.Clean(name) || path.IsAbs(name) || name == "." || name == ".." ||
		strings.HasPrefix(name, "../") || strings.ContainsAny(name, `\:`+"\x00") {
		return fmt.Errorf("%q is not a path inside the agent's folder", name)
	}
	return nil
}
