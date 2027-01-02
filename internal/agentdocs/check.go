package agentdocs

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// entries are the files that agents read by themselves, or that contributors do.
// Everything else has to be reachable from AGENTS.md.
var entries = []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", "CONTRIBUTING.md"}

// AGENTS.md is loaded whole into every conversation, and Codex stops reading at
// 32 KiB for all such files together.
const (
	mostLines = 200
	mostBytes = 16 * 1024
)

// Check returns what is wrong with the files for agents, one sentence each.
func Check(root string) ([]string, error) {
	r, err := open(root)
	if err != nil {
		return nil, err
	}
	c := &checker{repo: r}
	if c.targets, err = r.makeTargets(); err != nil {
		return nil, err
	}
	if c.scripts, err = r.npmScripts(); err != nil {
		return nil, err
	}
	for _, step := range []func() error{
		c.generatedFiles, c.packages, c.windowFolders, c.documents, c.size, c.skills, c.generatedList,
	} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	return c.problems, nil
}

type checker struct {
	*repo
	targets  []string
	scripts  map[string]string
	problems []string
}

func (c *checker) problem(format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, args...))
}

func (c *checker) generatedFiles() error {
	files, err := c.generated()
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		now := ""
		if c.files[name] {
			if now, err = read(c.root, name); err != nil {
				return err
			}
		}
		if now != files[name] {
			c.problem("%s is out of date: run `make generate` and commit it", name)
		}
	}
	for _, name := range c.outdatedCopies(files) {
		c.problem("%s is the copy of a skill that is gone: run `make generate`", name)
	}
	return nil
}

func (c *checker) packages() error {
	for _, dir := range slices.Sorted(maps.Keys(c.repo.packages)) {
		if !opening.MatchString(c.repo.packages[dir].doc + " ") {
			c.problem("%s has no package comment (\"// Package … does …\"), which the map of the code is made from", dir)
		}
	}
	return nil
}

func (c *checker) windowFolders() error {
	const list = ".agents/context/window.md"
	text, err := read(c.root, list)
	if err != nil {
		return err
	}
	for _, dir := range slices.Sorted(maps.Keys(c.dirs)) {
		if path.Dir(dir) == "frontend/src" && !strings.Contains(text, "`"+dir+"`") {
			c.problem("%s says nothing about the folder %s", list, dir)
		}
	}
	return nil
}

func (c *checker) size() error {
	text, err := read(c.root, "AGENTS.md")
	if err != nil {
		return err
	}
	if lines := strings.Count(text, "\n"); lines > mostLines || len(text) > mostBytes {
		c.problem("AGENTS.md has %d lines and %d bytes, and every conversation loads it: keep it below %d and %d, details go into .agents",
			lines, len(text), mostLines, mostBytes)
	}
	return nil
}

// documents checks what the files name, and that each can be found.
func (c *checker) documents() error {
	linked := map[string]bool{}
	for _, name := range entries {
		linked[name] = true
	}
	var all []string
	for name := range c.files {
		if slices.Contains(entries, name) || strings.HasPrefix(name, ".agents/") && strings.HasSuffix(name, ".md") {
			all = append(all, name)
		}
	}
	slices.Sort(all)
	for _, name := range entries {
		if !c.files[name] {
			c.problem("%s is missing", name)
		}
	}
	for _, name := range all {
		text, err := read(c.root, name)
		if err != nil {
			return err
		}
		for _, target := range c.document(name, text) {
			linked[target] = true
		}
	}
	for _, name := range all {
		if !linked[name] && !strings.HasPrefix(name, skills) {
			c.problem("no other file links to %s, so no agent finds it", name)
		}
	}
	return nil
}

var (
	fence      = regexp.MustCompile("(?s)```(\\w*)\n(.*?)\n *```")
	codeSpan   = regexp.MustCompile("`([^`\n]+)`")
	link       = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	importLine = regexp.MustCompile(`(?m)^@(\S+)$`)
	comment    = regexp.MustCompile(`(^|\s)#.*$`)
)

// document checks one file and returns the files it links to.
func (c *checker) document(name, text string) []string {
	said := map[string]bool{}
	report := func(what string) {
		if !said[what] {
			said[what] = true
			c.problem("%s names %s", name, what)
		}
	}
	for _, block := range fence.FindAllStringSubmatch(text, -1) {
		if block[1] != "bash" {
			continue
		}
		for line := range strings.Lines(block[2]) {
			c.code(strings.TrimSpace(comment.ReplaceAllString(line, "")), report)
		}
	}
	prose := fence.ReplaceAllString(text, "")
	for _, span := range codeSpan.FindAllStringSubmatch(prose, -1) {
		c.code(span[1], report)
	}

	var targets []string
	places := append(link.FindAllStringSubmatch(codeSpan.ReplaceAllString(prose, ""), -1), importLine.FindAllStringSubmatch(prose, -1)...)
	for _, place := range places {
		target, _, _ := strings.Cut(place[1], "#")
		if target == "" || strings.Contains(target, ":") {
			continue
		}
		target = path.Join(path.Dir(name), target)
		if !c.exists(target) {
			report(fmt.Sprintf("the file %s, which is not there", target))
		}
		targets = append(targets, target)
	}
	return targets
}

var (
	madeUp    = regexp.MustCompile(`[<>{}…$=~]|^[-@/\\]|://|^v?\d`)
	fileName  = regexp.MustCompile(`^[A-Za-z0-9][\w.-]*\.(go|ts|tsx|mjs|md|sh|ps1|json|yml|css|toml)$`)
	qualified = regexp.MustCompile(`\b([a-z][a-z0-9]*)\.([A-Z]\w*)`)
	// A name with a capital or an underscore inside is an identifier, not a word.
	identifier = regexp.MustCompile(`^(\w*[a-z0-9][A-Z]\w*|\w+_\w+)$`)
)

// code checks a command, path or identifier that a file shows as code.
func (c *checker) code(text string, report func(string)) {
	fields := strings.Fields(text)
	for i, field := range fields {
		next := ""
		if i+1 < len(fields) {
			next = fields[i+1]
		}
		switch {
		case field == "make" && next != "" && !slices.Contains(c.targets, next):
			report(fmt.Sprintf("`make %s`, which is no target of the Makefile", next))
		case field == "npm" && next == "run" && i+2 < len(fields):
			if script := fields[i+2]; c.scripts[script] == "" {
				report(fmt.Sprintf("`npm run %s`, which is no script of frontend/package.json", script))
			}
		}
		c.field(strings.Trim(field, `"'(),;:`), report)
	}
}

func (c *checker) field(field string, report func(string)) {
	if madeUp.MatchString(field) {
		// The name of a variable in front of its value still has to be known.
		if name, _, ok := strings.Cut(field, "="); !ok || !strings.HasPrefix(name, "CULLSNAP_") {
			return
		} else {
			field = name
		}
	}
	if strings.Contains(field, "/") {
		first, _, _ := strings.Cut(strings.TrimPrefix(field, "./"), "/")
		if strings.Contains(strings.TrimPrefix(first, "."), ".") {
			return // the import path of another module
		}
		name := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(field, "./"), "..."), "/")
		// What is said about the window may leave out its folder.
		if !c.exists(name) && !c.exists("frontend/"+name) && !c.imports[name] {
			report(fmt.Sprintf("the path %s, which is not there", name))
		}
		return
	}
	if fileName.MatchString(field) {
		if !c.names[field] {
			report(fmt.Sprintf("the file %s, which is not there", field))
		}
		return
	}
	for _, match := range qualified.FindAllStringSubmatch(field, -1) {
		if known, has := c.packageHas(match[1], match[2]); known && !has {
			report(fmt.Sprintf("%s.%s, which the package no longer has", match[1], match[2]))
		}
	}
	for _, name := range word.FindAllString(field, -1) {
		if identifier.MatchString(name) && !c.words[name] {
			report(fmt.Sprintf("%s, which is nowhere in the code", name))
		}
	}
}

// packageHas reports whether a package of that name is known, and whether one
// of them uses the identifier.
func (c *checker) packageHas(pkg, name string) (known, has bool) {
	for _, p := range c.repo.packages {
		if p.name == pkg {
			known = true
			has = has || p.words[name]
		}
	}
	return known, has
}

var skillHead = regexp.MustCompile(`^---\nname: (\S+)\ndescription: (.+)\n---\n`)

func (c *checker) skills() error {
	found := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(c.files)) {
		rest, ok := strings.CutPrefix(name, skills)
		if !ok {
			continue
		}
		folder, _, _ := strings.Cut(rest, "/")
		found[folder] = found[folder] || rest == folder+"/SKILL.md"
	}
	for _, folder := range slices.Sorted(maps.Keys(found)) {
		if !found[folder] || !strings.HasPrefix(folder, ownSkill) {
			c.problem("%s%s needs a SKILL.md and a name that begins with %s", skills, folder, ownSkill)
			continue
		}
		text, err := read(c.root, skills+folder+"/SKILL.md")
		if err != nil {
			return err
		}
		head := skillHead.FindStringSubmatch(text)
		if len(head) < 3 || head[1] != folder || len(head[2]) > 1024 {
			c.problem("%s%s/SKILL.md must begin with its folder's name and a description of at most 1024 characters", skills, folder)
		}
	}
	return nil
}

// generatedList checks the list that the hook for agents reads.
func (c *checker) generatedList() error {
	const list = ".agents/generated-files.json"
	text, err := read(c.root, list)
	if err != nil {
		return err
	}
	var files []struct{ Path, By string }
	if err := json.Unmarshal([]byte(text), &files); err != nil {
		return fmt.Errorf("failed to read %s: %w", list, err)
	}
	for _, file := range files {
		if !c.exists(strings.TrimSuffix(file.Path, "/")) || file.By == "" {
			c.problem("%s names %s, which is not there or has no command", list, file.Path)
		}
	}
	return nil
}
