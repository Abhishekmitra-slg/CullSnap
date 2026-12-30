//go:build windows

package device

import (
	"context"
	"cullsnap/internal/logger"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strconv"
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

func TestImport_ReportsUnreadableStorage(t *testing.T) {
	phone := newPhone(t, map[string]string{"S/DCIM/A/1.jpg": "x"})
	storages := `(fakeFolder @((realFolder '` + phone + `').Items().Item(0); (fakeItem 'SD Card' '' $null)))`
	shell := mockShell(`(fakeItem 'P' '` + phonePath("serial1") + `' ` + storages + `)`)
	dest := t.TempDir()
	_, err := runImport(t, shell, Device{Name: "P", instanceID: testInstanceID}, dest)
	if err == nil || !strings.Contains(err.Error(), "could not be imported") {
		t.Errorf("error = %v, want a report of the unreadable storage", err)
	}
	wantTree(t, dest, map[string]string{"A/1.jpg": "x"})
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

// slowCopy replaces the shell's copy into the staging folder. The file appears
// about a second after CopyHere returns, with the given number of bytes.
func slowCopy(bytes int) string {
	return `
$global:copyBytes = ` + strconv.Itoa(bytes) + `
$global:mockedNewObject = ${function:New-Object}
function New-Object { param($ComObject)
    $shell = & $global:mockedNewObject -ComObject $ComObject
    $shell | Add-Member -Force -PassThru ScriptMethod Namespace { param($path)
        if ($path -is [int]) { return $global:thisPC }
        if ([string]$path -notlike '*cullsnap-import-*') { return realFolder $path }
        $staging = [pscustomobject]@{ Dir = [string]$path }
        $staging | Add-Member -PassThru ScriptMethod CopyHere { param($item, $flags)
            $content = [System.IO.File]::ReadAllBytes($item.Path)
            $part = $this.Dir + '.part'
            [System.IO.File]::WriteAllBytes($part, $content[0..($global:copyBytes - 1)])
            $target = Join-Path $this.Dir ([System.IO.Path]::GetFileName($item.Path))
            Start-Process -WindowStyle Hidden cmd.exe "/c ping -n 2 127.0.0.1 >nul & move ""$part"" ""$target"""
        }
    }
}
`
}

func TestImport_IncompleteCopies(t *testing.T) {
	const content = "0123456789"
	tests := []struct {
		name, deviceType string
		copyBytes        int
		want             map[string]string
		wantErr          string
	}{
		{"late but complete", "android", 10, map[string]string{"A/1.jpg": content}, ""},
		{"cut short", "android", 5, map[string]string{}, "could not be imported"},
		{"cut short, unknown device", "camera", 5, map[string]string{}, "could not be imported"},
		{"other size from an iPhone", "iphone", 5, map[string]string{"A/1.jpg": content[:5]}, "may be incomplete"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			phone := newPhone(t, map[string]string{"S/DCIM/A/1.jpg": content})
			shell := mockShell(phoneItem("P", phonePath("serial1"), phone)) + slowCopy(tt.copyBytes)
			dest := t.TempDir()
			dev := Device{Name: "P", Type: tt.deviceType, instanceID: testInstanceID}
			_, err := runImport(t, shell, dev, dest)
			if (err == nil) != (tt.wantErr == "") || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
			wantTree(t, dest, tt.want)
			if tt.deviceType == "iphone" { // the same content again proves the transfer
				if _, err := runImport(t, shell, dev, dest); err != nil {
					t.Errorf("second import: %v", err)
				}
				wantTree(t, dest, tt.want)
			}
		})
	}
}

func TestImport_RequiresCompleteEvent(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	const script = `[Console]::Out.WriteLine('{"type":"enumerate_done","total":3}')`
	if _, _, err := importFromPortable(context.Background(), script, Device{Name: "P"}, t.TempDir()); err == nil {
		t.Error("want an error when the script ends without a complete event")
	}
}

// cancelOnFile cancels once path exists.
func cancelOnFile(t *testing.T, path string) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	ctx, stop := context.WithCancel(ctx)
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(path); err == nil {
				stop()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	return ctx
}

// stuckCopy lets the shell copy 1.jpg and then hang inside the copy of 2.jpg,
// after it has written part of it and the file marker.
func stuckCopy(marker string) string {
	return `
$global:marker = '` + marker + `'
$global:mockedNewObject = ${function:New-Object}
function New-Object { param($ComObject)
    $shell = & $global:mockedNewObject -ComObject $ComObject
    $shell | Add-Member -Force -PassThru ScriptMethod Namespace { param($path)
        if ($path -is [int]) { return $global:thisPC }
        if ([string]$path -notlike '*cullsnap-import-*') { return realFolder $path }
        $staging = [pscustomobject]@{ Dir = [string]$path }
        $staging | Add-Member -PassThru ScriptMethod CopyHere { param($item, $flags)
            $target = Join-Path $this.Dir ([System.IO.Path]::GetFileName($item.Path))
            if ($target -like '*2.jpg') {
                [System.IO.File]::WriteAllText($target, 'x')
                [System.IO.File]::WriteAllText($global:marker, 'x')
                Start-Sleep -Seconds 300
            }
            [System.IO.File]::Copy($item.Path, $target)
        }
    }
}
`
}

func TestImport_Cancelled(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	phone := newPhone(t, map[string]string{"S/DCIM/A/1.jpg": "first", "S/DCIM/A/2.jpg": "second"})
	marker := filepath.Join(t.TempDir(), "copying")
	shell := mockShell(phoneItem("P", phonePath("serial1"), phone)) + stuckCopy(marker)
	dest := t.TempDir()
	dev := Device{Name: "P", instanceID: testInstanceID}

	_, count, err := importFromPortable(cancelOnFile(t, marker), shell+importScript, dev, dest)
	if count != 1 || !errors.Is(err, context.Canceled) {
		t.Errorf("import = %d, %v; want 1, context.Canceled", count, err)
	}
	wantTree(t, dest, map[string]string{"A/1.jpg": "first"})

	if count, err := runImport(t, mockShell(phoneItem("P", phonePath("serial1"), phone)), dev, dest); count != 2 || err != nil {
		t.Errorf("second import = %d, %v; want 2, nil", count, err)
	}
	wantTree(t, dest, map[string]string{"A/1.jpg": "first", "A/2.jpg": "second"})
}

func TestImport_CancelRemovesUnfinishedMove(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	// Stops where a move from a staging folder on another drive would be.
	marker := filepath.Join(t.TempDir(), "moving")
	script := `$params = [Console]::In.ReadToEnd() | ConvertFrom-Json
[System.IO.File]::WriteAllText((Join-Path $params.destDir $params.partName), 'half a photo')
[System.IO.File]::WriteAllText((Join-Path $params.destDir 'done.jpg'), 'photo')
[System.IO.File]::WriteAllText('` + marker + `', 'x')
Start-Sleep -Seconds 300
`
	dest := t.TempDir()
	_, count, err := importFromPortable(cancelOnFile(t, marker), script, Device{Name: "P"}, dest)
	if count != 1 || !errors.Is(err, context.Canceled) {
		t.Errorf("import = %d, %v; want 1, context.Canceled", count, err)
	}
	wantTree(t, dest, map[string]string{"done.jpg": "photo"})
}

func TestImport_RemovesUnfinishedMove(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	// Stops where a move from a staging folder on another drive would be.
	script := `$params = [Console]::In.ReadToEnd() | ConvertFrom-Json
[System.IO.File]::WriteAllText((Join-Path $params.destDir $params.partName), 'half a photo')
[System.IO.File]::WriteAllText((Join-Path $params.destDir 'done.jpg'), 'photo')
exit 1
`
	dest := t.TempDir()
	if _, _, err := importFromPortable(t.Context(), script, Device{Name: "P"}, dest); err == nil {
		t.Error("want an error when the script stops early")
	}
	wantTree(t, dest, map[string]string{"done.jpg": "photo"})
}
