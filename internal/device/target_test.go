//go:build darwin || linux || windows

package device

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// connectCard makes ImportFromDevice see a memory card mounted at root.
func connectCard(t *testing.T, root string) {
	t.Helper()
	previous := findDevice
	findDevice = func(serial string) (Device, bool) {
		return Device{Name: "Card", Serial: serial, Type: "storage", MountPath: root}, true
	}
	t.Cleanup(func() { findDevice = previous })
}

func TestImportFromDevice_RefusesFolderOnTheDevice(t *testing.T) {
	card := newCard(t, map[string]cardFile{"100CANON/a.jpg": {content: "a"}})
	connectCard(t, card)

	for _, baseDir := range []string{card, filepath.Join(card, "Imports")} {
		if err := CheckTarget("card", baseDir); err == nil {
			t.Errorf("CheckTarget(%q) = nil, want an error", baseDir)
		}
		if _, _, err := ImportFromDevice(context.Background(), "card", baseDir, t.TempDir()); err == nil {
			t.Errorf("ImportFromDevice into %q succeeded", baseDir)
		}
	}
	entries, err := os.ReadDir(card)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("entries on the card = %v, want only DCIM", entries)
	}
	if err := CheckTarget("card", t.TempDir()); err != nil {
		t.Errorf("CheckTarget of another folder: %v", err)
	}
}

func TestImportFromDevice_KeepsTheUsersFiles(t *testing.T) {
	card := newCard(t, map[string]cardFile{"100CANON/a.jpg": {content: "from the card"}})
	connectCard(t, card)
	baseDir := t.TempDir()
	importDir := filepath.Join(baseDir, "card")

	own := map[string]string{
		"100CANON/a.jpg":      "edited by the user",
		"100CANON/a.jpg.part": "not ours either",
		".hidden":             "hidden",
		"notes.txt":           "notes",
	}
	for name, content := range own {
		writeFile(t, filepath.Join(importDir, filepath.FromSlash(name)), content)
	}
	outside := filepath.Join(t.TempDir(), "elsewhere.jpg")
	writeFile(t, outside, "elsewhere")
	links := map[string]string{
		filepath.Join(importDir, "link.jpg"):   outside,
		filepath.Join(importDir, "broken.jpg"): filepath.Join(baseDir, "gone"),
	}
	for link, target := range links {
		if err := os.Symlink(target, link); err != nil {
			t.Log("links are not permitted:", err)
			links = nil
			break
		}
	}

	if _, _, err := ImportFromDevice(context.Background(), "card", baseDir, t.TempDir()); err != nil {
		t.Fatal(err)
	}

	own["100CANON/a (2).jpg"] = "from the card"
	own["outside"] = "elsewhere"
	for name, want := range own {
		path := filepath.Join(importDir, filepath.FromSlash(name))
		if name == "outside" {
			path = outside
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	for link := range links {
		if _, err := os.Lstat(link); err != nil {
			t.Errorf("the user's link is gone: %v", err)
		}
	}
	if len(links) > 0 {
		if got := reportLinksLeavingFolder(importDir); got != len(links) {
			t.Errorf("reportLinksLeavingFolder = %d, want %d", got, len(links))
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
