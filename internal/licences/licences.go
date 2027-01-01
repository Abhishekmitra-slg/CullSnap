// Package licences collects the licence texts of the Go code that is built into
// the app, for the About window. The list is generated from what the compiler
// links rather than written by hand, so that a new module can't be forgotten,
// and a licence that has not been looked at stops the generator.
package licences

import (
	"bytes"
	"context"
	"cullsnap/internal/hiddenexec"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Target is the file the window reads, from the repository's root.
const Target = "frontend/src/components/licences-go.json"

// Entry is one licence in the About window.
type Entry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license"`
	Text    string `json:"text"`
}

type module struct {
	path, version, dir string
}

var (
	// The file that says under which terms a module is given.
	mainFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying)(\.(txt|md))?$`)
	// Notices that have to go along with it. Logos have their own terms and
	// are not part of the app.
	noticeFile = regexp.MustCompile(`(?i)^(notice|patents|licen[cs]e-[a-z0-9_-]+)(\.(txt|md))?$`)
)

// Collect lists the Go standard library and every module linked into the app on
// any of the systems it is released for. root is the repository's root.
func Collect(ctx context.Context, root string) ([]Entry, error) {
	modules := map[string]module{}
	for _, system := range []string{"darwin", "windows", "linux"} {
		if err := addModules(ctx, root, system, modules); err != nil {
			return nil, err
		}
	}

	goroot, err := run(ctx, root, nil, "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	standard, err := entry(module{path: "Go standard library and runtime", dir: strings.TrimSpace(string(goroot))})
	if err != nil {
		return nil, err
	}

	entries := []Entry{standard}
	paths := make([]string, 0, len(modules))
	for path := range modules {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		m := modules[path]
		e, err := entry(m)
		if err != nil {
			return nil, err
		}
		// The MPL asks that people are told where the source is.
		e.Text = fmt.Sprintf("Source: https://pkg.go.dev/%s@%s\n\n%s", m.path, m.version, e.Text)
		entries = append(entries, e)
	}
	return entries, nil
}

// Encode is the form the list has in Target.
func Encode(entries []Entry) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(entries); err != nil {
		return nil, fmt.Errorf("failed to encode the licences: %w", err)
	}
	return out.Bytes(), nil
}

func run(ctx context.Context, root string, env []string, args ...string) ([]byte, error) {
	cmd := hiddenexec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to run go %s: %w: %s", args[0], err, stderr.String())
	}
	return out, nil
}

// addModules adds the modules of every package the app imports on a system.
// -e lets it list the app before the frontend it embeds has been built; a module
// that could not be loaded has no folder and is reported below.
func addModules(ctx context.Context, root, system string, into map[string]module) error {
	out, err := run(ctx, root,
		[]string{"GOOS=" + system, "GOARCH=amd64", "CGO_ENABLED=1", "GOFLAGS="},
		"list", "-e", "-deps", "-tags", "desktop,production,webkit2_41",
		"-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{if .Replace}}{{.Replace.Dir}}{{else}}{{.Dir}}{{end}}{{end}}{{end}}",
		".")
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(out)) {
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(fields) != 3 {
			continue
		}
		if fields[2] == "" {
			return fmt.Errorf("module %s is not downloaded: run go mod download", fields[0])
		}
		into[fields[0]] = module{path: fields[0], version: fields[1], dir: fields[2]}
	}
	return nil
}

func entry(m module) (Entry, error) {
	files, err := os.ReadDir(m.dir)
	if err != nil {
		return Entry{}, fmt.Errorf("failed to read the folder of %s: %w", m.path, err)
	}
	var terms, notices []string
	for _, f := range files {
		switch {
		case f.IsDir() || strings.Contains(strings.ToUpper(f.Name()), "LOGO"):
		case mainFile.MatchString(f.Name()):
			terms = append(terms, f.Name())
		case noticeFile.MatchString(f.Name()):
			notices = append(notices, f.Name())
		}
	}
	if len(terms) == 0 {
		return Entry{}, fmt.Errorf("%s has no licence file", m.path)
	}

	var texts, names []string
	for i, file := range append(terms, notices...) {
		data, err := fs.ReadFile(os.DirFS(filepath.Clean(m.dir)), file)
		if err != nil {
			return Entry{}, fmt.Errorf("failed to read %s of %s: %w", file, m.path, err)
		}
		text := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		texts = append(texts, text)
		if i >= len(terms) {
			continue
		}
		name, err := classify(text)
		if err != nil {
			return Entry{}, fmt.Errorf("%s: %w", m.path, err)
		}
		names = append(names, name)
	}
	return Entry{
		Name:    m.path,
		Version: m.version,
		License: strings.Join(names, ", "),
		Text:    strings.Join(texts, "\n\n"),
	}, nil
}

var errUnknownLicence = errors.New("the licence is not one that has been cleared to ship with the app")

// classify names the licence of a text. Only the licences that the app is known
// to be able to ship are named: anything else, the GPL family included, needs a
// person to decide.
func classify(text string) (string, error) {
	// Line breaks differ between copies of the same licence.
	words := strings.Join(strings.Fields(text), " ")
	has := func(part string) bool { return strings.Contains(words, part) }

	// The MPL names the GPL as a licence it may be combined with, so it comes first.
	if has("Mozilla Public License") && has("2.0") {
		return "MPL-2.0", nil
	}
	if has("GNU GENERAL PUBLIC LICENSE") || has("GNU LESSER GENERAL") || has("GNU AFFERO") {
		return "", errUnknownLicence
	}
	var found []string
	if has("Permission is hereby granted, free of charge") {
		found = append(found, "MIT")
	}
	if has("Apache License") && has("2.0") {
		found = append(found, "Apache-2.0")
	}
	if has("Permission to use, copy, modify, and") {
		found = append(found, "ISC")
	}
	if has("Redistribution and use in source and binary forms") {
		if has("Neither the name") || has("names of its contributors") || has("name of the author") {
			found = append(found, "BSD-3-Clause")
		} else {
			found = append(found, "BSD-2-Clause")
		}
	}
	if len(found) == 0 {
		return "", errUnknownLicence
	}
	return strings.Join(found, " AND "), nil
}
