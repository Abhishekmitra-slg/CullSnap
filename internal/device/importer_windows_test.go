//go:build windows

package device

import (
	"context"
	"cullsnap/internal/logger"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mockShell replaces "This PC" with the given PowerShell item expressions. All
// other folders come from the real Windows shell, so importScript enumerates and
// copies real files. Only the MTP transfer itself needs an actual device.
func mockShell(items ...string) string {
	return `
$global:realShell = [Activator]::CreateInstance([type]::GetTypeFromProgID('Shell.Application'))
function realFolder($path) { $global:realShell.Namespace([string]$path) }
function fakeFolder($items) {
    $folder = [pscustomobject]@{ Children = @($items) }
    $folder | Add-Member -PassThru ScriptMethod Items { $this.Children }
}
function fakeItem($name, $path, $folder) {
    [pscustomobject]@{ Name = $name; Path = $path; GetFolder = $folder; IsFolder = $true }
}
$global:thisPC = fakeFolder @(` + strings.Join(items, "; ") + `)
function New-Object { param($ComObject)
    $shell = [pscustomobject]@{}
    $shell | Add-Member -PassThru ScriptMethod Namespace { param($path)
        if ($path -is [int]) { $global:thisPC } else { realFolder $path }
    }
}
`
}

const testInstanceID = `USB\VID_05AC&PID_12A8\SERIAL1`

func phonePath(serial string) string {
	return `::{20D04FE0-3AEA-1069-A2D8-08002B30309D}\\\?\usb#vid_05ac&pid_12a8#` + serial + `#{6ac27878-a6fa-4155-ba85-f98f491d4f33}`
}

// phoneItem is an item of "This PC" whose storages are the folders in dir.
func phoneItem(name, path, dir string) string {
	return `(fakeItem '` + name + `' '` + path + `' (realFolder '` + dir + `'))`
}

// newPhone creates a directory laid out like a phone. Keys are paths below the
// phone's root, such as "Internal Storage/DCIM/100APPLE/IMG_0001.JPG".
func newPhone(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func runImport(t *testing.T, shell string, dev Device, dest string) (int, error) {
	t.Helper()
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, count, err := importFromPortable(ctx, shell+importScript, dev, dest)
	return count, err
}

func wantTree(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	if got := readTree(t, dir); !maps.Equal(got, want) {
		t.Errorf("imported files = %q\nwant %q", got, want)
	}
}

func TestImport_CopiesEverything(t *testing.T) {
	phone := newPhone(t, map[string]string{
		"Internal Storage/DCIM/100APPLE/IMG_0001.JPG":        "first",
		"Internal Storage/DCIM/100APPLE/IMG_0002 [edit].JPG": "second",
		"Internal Storage/DCIM/Camera/Burst/IMG_0003.JPG":    "nested",
		"Internal Storage/DCIM/loose.jpg":                    "directly in DCIM",
		"Internal Storage/Music/song.mp3":                    "not a photo",
		"SD Card/DCIM/100CANON/IMG_0004.JPG":                 "second storage",
	})
	want := map[string]string{
		"100APPLE/IMG_0001.JPG":        "first",
		"100APPLE/IMG_0002 [edit].JPG": "second",
		"Camera/Burst/IMG_0003.JPG":    "nested",
		"loose.jpg":                    "directly in DCIM",
		"100CANON/IMG_0004.JPG":        "second storage",
	}
	// Non-ASCII device and folder names also cover how stdin is decoded.
	const name = "Zoë 手机"
	shell := mockShell(phoneItem("Zoë 手机", phonePath("serial1"), phone))
	dev := Device{Name: name, instanceID: testInstanceID}
	dest := filepath.Join(t.TempDir(), "Zoë 写真")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, run := range []string{"first import", "repeated import"} {
		count, err := runImport(t, shell, dev, dest)
		if err != nil {
			t.Fatalf("%s: %v", run, err)
		}
		if count != len(want) {
			t.Errorf("%s: count = %d, want %d", run, count, len(want))
		}
		wantTree(t, dest, want)
	}
}

func TestImport_NonASCIINameFallback(t *testing.T) {
	phone := newPhone(t, map[string]string{"S/DCIM/A/1.jpg": "x"})
	dest := t.TempDir()
	// The path does not identify the device, so it is found by its name.
	if _, err := runImport(t, mockShell(phoneItem("Zoë 手机", "opaque", phone)), Device{Name: "Zoë 手机"}, dest); err != nil {
		t.Fatal(err)
	}
	wantTree(t, dest, map[string]string{"A/1.jpg": "x"})
}

func TestImport_NeverOverwrites(t *testing.T) {
	const photo = "S/DCIM/100CANON/IMG_0001.JPG"
	dest := t.TempDir()
	dev := Device{Name: "EOS R5", instanceID: testInstanceID}
	want := map[string]string{}
	// The camera reuses the file name: same length first, then another length.
	for i, step := range []struct{ content, savedAs string }{
		{"photo A", "100CANON/IMG_0001.JPG"},
		{"photo B", "100CANON/IMG_0001 (2).JPG"},
		{"longer photo C", "100CANON/IMG_0001 (3).JPG"},
	} {
		camera := newPhone(t, map[string]string{photo: step.content})
		taken := time.Date(2026, 1, 1+i, 12, 0, 0, 0, time.Local)
		if err := os.Chtimes(filepath.Join(camera, filepath.FromSlash(photo)), taken, taken); err != nil {
			t.Fatal(err)
		}
		want[step.savedAs] = step.content
		shell := mockShell(phoneItem("EOS R5", phonePath("serial1"), camera))
		for range 2 { // importing the same photo again must not add a copy
			if _, err := runImport(t, shell, dev, dest); err != nil {
				t.Fatal(err)
			}
			wantTree(t, dest, want)
		}
	}
}

func TestImport_PicksTheRightDevice(t *testing.T) {
	mine := newPhone(t, map[string]string{"S/DCIM/A/1.jpg": "mine"})
	other := newPhone(t, map[string]string{"S/DCIM/A/1.jpg": "other"})
	const name = "Apple iPhone"
	tests := []struct {
		name    string
		items   []string
		want    string
		wantErr string
	}{
		{"same name, different ID", []string{phoneItem(name, phonePath("serial10"), other), phoneItem(name, phonePath("serial1"), mine)}, "mine", ""},
		{"only another phone with that name", []string{phoneItem(name, phonePath("serial2"), other)}, "", "not found"},
		{"name shared, IDs unknown", []string{phoneItem(name, "a", other), phoneItem(name, "b", mine)}, "", "More than one device"},
		{"nothing connected", nil, "", "not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dest := t.TempDir()
			_, err := runImport(t, mockShell(tt.items...), Device{Name: name, instanceID: testInstanceID}, dest)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want %q", err, tt.wantErr)
				}
				wantTree(t, dest, map[string]string{})
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantTree(t, dest, map[string]string{"A/1.jpg": tt.want})
		})
	}
}

func TestImport_RejectsUnsafeFolderNames(t *testing.T) {
	good := newPhone(t, map[string]string{"1.jpg": "good"})
	evil := newPhone(t, map[string]string{"evil.jpg": "evil"})
	for _, folder := range []string{`..`, `.`, `..\..\up`, `a/b`, `C:`, `.. `, `NUL`} {
		t.Run(folder, func(t *testing.T) {
			dcim := `(fakeFolder @((fakeItem '` + folder + `' '' (realFolder '` + evil + `')); (fakeItem 'A' '' (realFolder '` + good + `'))))`
			storage := `(fakeFolder @(fakeItem 'DCIM' '' ` + dcim + `))`
			phone := `(fakeItem 'P' '` + phonePath("serial1") + `' (fakeFolder @(fakeItem 'S' '' ` + storage + `)))`

			parent := t.TempDir()
			dest := filepath.Join(parent, "x", "y", "dest")
			if err := os.MkdirAll(dest, 0o700); err != nil {
				t.Fatal(err)
			}
			_, err := runImport(t, mockShell(phone), Device{Name: "P", instanceID: testInstanceID}, dest)
			if err == nil || !strings.Contains(err.Error(), "could not be imported") {
				t.Errorf("error = %v, want a report of the skipped folder", err)
			}
			wantTree(t, parent, map[string]string{"x/y/dest/A/1.jpg": "good"})
		})
	}
}
