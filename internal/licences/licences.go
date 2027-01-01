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
	"maps"
	"os"
	"path"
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
	// The folders of the packages that are linked into the app. A part of a
	// module can come with a licence of its own, beside it or above it.
	packages []string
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
	modules := map[string]*module{}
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
		e, err := entry(*m)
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

// addModules adds every package the app imports on a system to its module.
// -e lets it list the app before the frontend it embeds has been built; a module
// that could not be loaded has no folder and is reported below.
func addModules(ctx context.Context, root, system string, into map[string]*module) error {
	out, err := run(ctx, root,
		[]string{"GOOS=" + system, "GOARCH=amd64", "CGO_ENABLED=1", "GOFLAGS="},
		"list", "-e", "-deps", "-tags", "desktop,production,webkit2_41",
		"-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{if .Replace}}{{.Replace.Dir}}{{else}}{{.Dir}}{{end}}{{end}}{{end}}\t{{.Dir}}",
		".")
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(out)) {
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		// The app's own packages and the standard library have no module here.
		if len(fields) != 4 || fields[0] == "" {
			continue
		}
		if fields[2] == "" {
			return fmt.Errorf("module %s is not downloaded: run go mod download", fields[0])
		}
		if into[fields[0]] == nil {
			into[fields[0]] = &module{path: fields[0], version: fields[1], dir: fields[2]}
		}
		into[fields[0]].packages = append(into[fields[0]].packages, fields[3])
	}
	return nil
}

// folders lists, as paths below the module's own folder, that folder and every
// one between it and a linked package.
func folders(m module) ([]string, error) {
	found := map[string]bool{".": true}
	for _, dir := range m.packages {
		below, err := filepath.Rel(m.dir, dir)
		if err != nil || !filepath.IsLocal(below) {
			return nil, fmt.Errorf("package folder %s is not inside module %s", dir, m.path)
		}
		for part := filepath.ToSlash(below); part != "."; part = path.Dir(part) {
			found[part] = true
		}
	}
	return slices.Sorted(maps.Keys(found)), nil
}

// licenceFiles names the files that give a module's terms and the notices that
// go along with them, as paths below its folder.
func licenceFiles(m module) (terms, notices []string, err error) {
	dirs, err := folders(m)
	if err != nil {
		return nil, nil, err
	}
	for _, dir := range dirs {
		files, err := fs.ReadDir(os.DirFS(m.dir), dir)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read a folder of %s: %w", m.path, err)
		}
		for _, f := range files {
			switch {
			case f.IsDir() || strings.Contains(strings.ToUpper(f.Name()), "LOGO"):
			case mainFile.MatchString(f.Name()):
				terms = append(terms, path.Join(dir, f.Name()))
			case noticeFile.MatchString(f.Name()):
				notices = append(notices, path.Join(dir, f.Name()))
			}
		}
	}
	return terms, notices, nil
}

func entry(m module) (Entry, error) {
	terms, notices, err := licenceFiles(m)
	if err != nil {
		return Entry{}, err
	}
	if len(terms) == 0 {
		return Entry{}, fmt.Errorf("%s has no licence file", m.path)
	}

	var texts, names []string
	for i, file := range append(terms, notices...) {
		data, err := fs.ReadFile(os.DirFS(m.dir), file)
		if err != nil {
			return Entry{}, fmt.Errorf("failed to read %s of %s: %w", file, m.path, err)
		}
		text := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		if dir := path.Dir(file); dir != "." {
			texts = append(texts, fmt.Sprintf("For the part in %s:\n\n%s", dir, text))
		} else {
			texts = append(texts, text)
		}

		// A notice need not be a licence, but none may bring one of the GPL family.
		if i >= len(terms) {
			if mentionsGPL(text) {
				return Entry{}, fmt.Errorf("%s, %s: %w", m.path, file, errUnknownLicence)
			}
			continue
		}
		name, err := classify(text)
		if err != nil {
			return Entry{}, fmt.Errorf("%s, %s: %w", m.path, file, err)
		}
		for part := range strings.SplitSeq(name, " AND ") {
			if !slices.Contains(names, part) {
				names = append(names, part)
			}
		}
	}
	return Entry{
		Name:    m.path,
		Version: m.version,
		License: strings.Join(names, " AND "),
		Text:    strings.Join(texts, "\n\n"),
	}, nil
}

var errUnknownLicence = errors.New("the licence is not one that has been cleared to ship with the app")

// The MPL names the GPL family as licences its code may be combined with. That
// sentence puts nothing under them.
var mplSecondary = regexp.MustCompile(`secondary license.{0,20}means either the gnu general public.*?later versions of those licenses`)

// mentionsGPL says whether a text speaks of a licence of the GPL family, in any
// spelling, other than in the MPL's own definition.
func mentionsGPL(text string) bool {
	// Line breaks differ between copies of the same licence.
	words := strings.ToLower(strings.Join(strings.Fields(text), " "))
	words = mplSecondary.ReplaceAllString(words, "")
	for _, name := range []string{"gnu general public", "gnu lesser", "gnu library general", "gnu affero"} {
		if strings.Contains(words, name) {
			return true
		}
	}
	return false
}

// classify names the licence of a text. Only the licences that the app is known
// to be able to ship are named: anything else, the GPL family included, needs a
// person to decide.
func classify(text string) (string, error) {
	if mentionsGPL(text) {
		return "", errUnknownLicence
	}
	words := strings.Join(strings.Fields(text), " ")
	has := func(part string) bool { return strings.Contains(words, part) }

	if has("Mozilla Public License") && has("2.0") {
		return "MPL-2.0", nil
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
