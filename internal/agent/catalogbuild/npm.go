// Package catalogbuild fills in the pins of the catalog of agents: which packages
// each agent needs on each system, with their digests and the digest of the
// installed folder. It runs when the catalog is updated, never in the app.
package catalogbuild

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Locked is one package of an npm lock file.
type Locked struct {
	// Name is set where the folder's name is not the package's.
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Resolved  string   `json:"resolved"`
	Integrity string   `json:"integrity"`
	OS        []string `json:"os"`
	CPU       []string `json:"cpu"`
	Libc      []string `json:"libc"`
	Dev       bool     `json:"dev"`
	Link      bool     `json:"link"`
	InBundle  bool     `json:"inBundle"`
	// Path is the package's folder, the key in the lock file.
	Path string `json:"-"`
}

// PackageName is the name the registry knows the package by.
func (l Locked) PackageName() string {
	if l.Name != "" {
		return l.Name
	}
	const folder = "node_modules/"
	return l.Path[strings.LastIndex(l.Path, folder)+len(folder):]
}

// ParseLock reads the packages of an npm lock file of version 3.
func ParseLock(data []byte) ([]Locked, error) {
	var lock struct {
		Version  int               `json:"lockfileVersion"`
		Packages map[string]Locked `json:"packages"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("failed to read the lock file: %w", err)
	}
	if lock.Version != 3 {
		return nil, fmt.Errorf("lock file of version %d, want 3", lock.Version)
	}
	var packages []Locked
	for path := range lock.Packages {
		p := lock.Packages[path]
		// The empty path is the project itself, and a bundled package arrives
		// inside its parent's archive.
		if path == "" || p.Dev || p.InBundle {
			continue
		}
		p.Path = path
		if p.Link || !strings.HasPrefix(path, "node_modules/") || p.Version == "" ||
			!strings.HasPrefix(p.Resolved, "https://registry.npmjs.org/") || !strings.HasPrefix(p.Integrity, "sha512-") {
			return nil, fmt.Errorf("%s is not a package of the npm registry with a SHA-512", path)
		}
		packages = append(packages, p)
	}
	slices.SortFunc(packages, func(a, b Locked) int { return cmp.Compare(a.Path, b.Path) })
	return packages, nil
}

// For returns the packages npm would install on the platform, given as GOOS/GOARCH.
// Linux is taken to have the GNU C library.
func For(packages []Locked, platform string) ([]Locked, error) {
	goos, goarch, _ := strings.Cut(platform, "/")
	osName, ok := map[string]string{"linux": "linux", "darwin": "darwin", "windows": "win32"}[goos]
	cpu, known := map[string]string{"amd64": "x64", "arm64": "arm64"}[goarch]
	if !ok || !known {
		return nil, fmt.Errorf("unknown platform %q", platform)
	}
	libc := ""
	if goos == "linux" {
		libc = "glibc"
	}
	var selected []Locked
	for i := range packages {
		p := &packages[i]
		if fits(p.OS, osName) && fits(p.CPU, cpu) && (libc == "" || fits(p.Libc, libc)) {
			selected = append(selected, *p)
		}
	}
	return selected, nil
}

// fits reads npm's lists, where "!x" excludes x.
func fits(list []string, value string) bool {
	if slices.Contains(list, "!"+value) {
		return false
	}
	only := slices.ContainsFunc(list, func(s string) bool { return !strings.HasPrefix(s, "!") })
	return !only || slices.Contains(list, value)
}

// Digest returns the SHA-512 of an integrity value in hex.
func Digest(integrity string) (string, error) {
	encoded, ok := strings.CutPrefix(integrity, "sha512-")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil || len(raw) != 64 {
		return "", fmt.Errorf("%q is not a SHA-512 integrity value", integrity)
	}
	return hex.EncodeToString(raw), nil
}

// MinimumAge is how old every package has to be before it is pinned. Poisoned
// packages are usually found within days.
const MinimumAge = 7 * 24 * time.Hour

// CheckAge refuses a package that was published too recently.
func CheckAge(name, version string, published, now time.Time) error {
	if published.IsZero() {
		return fmt.Errorf("the registry does not say when %s@%s was published", name, version)
	}
	if age := now.Sub(published); age < MinimumAge {
		return fmt.Errorf("%s@%s was published %s ago, which is less than %s", name, version, age.Round(time.Hour), MinimumAge)
	}
	return nil
}

// Key is one signing key of the npm registry.
type Key struct {
	ID  string `json:"keyid"`
	Key string `json:"key"`
}

// Signature is the registry's signature of one package version.
type Signature struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

// CheckSignature verifies that the registry signed this name, version and integrity.
func CheckSignature(keys []Key, signatures []Signature, name, version, integrity string) error {
	message := sha256.Sum256([]byte(name + "@" + version + ":" + integrity))
	for _, s := range signatures {
		i := slices.IndexFunc(keys, func(k Key) bool { return k.ID == s.KeyID })
		if i < 0 {
			continue
		}
		der, err := base64.StdEncoding.DecodeString(keys[i].Key)
		if err != nil {
			return fmt.Errorf("failed to read the registry's key: %w", err)
		}
		parsed, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return fmt.Errorf("failed to read the registry's key: %w", err)
		}
		public, ok := parsed.(*ecdsa.PublicKey)
		if !ok {
			return errors.New("the registry's key is not an ECDSA key")
		}
		signature, err := base64.StdEncoding.DecodeString(s.Sig)
		if err == nil && ecdsa.VerifyASN1(public, message[:], signature) {
			return nil
		}
		return fmt.Errorf("the registry's signature of %s@%s is wrong", name, version)
	}
	return fmt.Errorf("%s@%s has no signature of a known key", name, version)
}
