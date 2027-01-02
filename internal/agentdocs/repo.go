package agentdocs

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// repo is what the files for agents are compared with.
type repo struct {
	root string
	// files are all paths from the root, with slashes.
	files map[string]bool
	// dirs are the folders that hold them.
	dirs map[string]bool
	// names are the base names of the files.
	names map[string]bool
	// words are the identifiers in the source.
	words map[string]bool
	// packages are the Go packages by their folder.
	packages map[string]*goPackage
	// imports are the import paths of the Go files.
	imports map[string]bool
}

type goPackage struct {
	name  string
	doc   string
	words map[string]bool
}

// skipped are folders whose content is not CullSnap's source: other people's
// code, build results and what a developer keeps on their own computer.
var skipped = []string{
	".claude/worktrees", ".git", ".worktrees", ".gemini", "build/bin", "frontend/dist", "frontend/dist-gallery", "frontend/node_modules",
	"frontend/test-results", "memory", "node_modules", "vendor",
}

var (
	sourceFile = regexp.MustCompile(`\.(go|ts|tsx|mjs|cjs|js|css|sh|ps1|py|yml|json)$|(^|/)Makefile$`)
	// The files for agents and their check don't count as source: a name that
	// only they know is gone from the code.
	notSource = regexp.MustCompile(`^(\.agents|\.claude|\.codex|internal/agentdocs|frontend/screenshots|third_party)/|licences(-go)?\.json$|package-lock\.json$`)
	word      = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
)

// Root returns the folder of go.mod, at or above dir.
func Root(dir string) (string, error) {
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("there is no go.mod here or above")
		}
		dir = parent
	}
}

// read returns a file with the line endings it has in the repository, which Git
// may have changed on Windows.
func read(root, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return "", fmt.Errorf("failed to read %s: %w", name, err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n"), nil
}

func open(root string) (*repo, error) {
	r := &repo{
		root: root, files: map[string]bool{}, dirs: map[string]bool{}, names: map[string]bool{},
		words: map[string]bool{}, packages: map[string]*goPackage{}, imports: map[string]bool{},
	}
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if entry.IsDir() {
			if slices.Contains(skipped, name) {
				return filepath.SkipDir
			}
			return nil
		}
		return r.add(name)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to read the repository: %w", err)
	}
	return r, nil
}

func (r *repo) add(name string) error {
	r.files[name] = true
	r.names[path.Base(name)] = true
	for dir := path.Dir(name); dir != "." && !r.dirs[dir]; dir = path.Dir(dir) {
		r.dirs[dir] = true
	}
	if !sourceFile.MatchString(name) || notSource.MatchString(name) {
		return r.addDoc(name, "")
	}
	text, err := read(r.root, name)
	if err != nil {
		return err
	}
	found := word.FindAllString(text, -1)
	for _, w := range found {
		r.words[w] = true
	}
	if err := r.addDoc(name, text); err != nil {
		return err
	}
	if p := r.packages[path.Dir(name)]; p != nil && strings.HasSuffix(name, ".go") {
		for _, w := range found {
			p.words[w] = true
		}
	}
	return nil
}

// addDoc notes the package of a Go file below internal or tools, and its comment.
func (r *repo) addDoc(name, text string) error {
	inTree := strings.HasPrefix(name, "internal/") || strings.HasPrefix(name, "tools/")
	if !inTree || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.Contains(name, "/testdata/") {
		return nil
	}
	if text == "" {
		var err error
		if text, err = read(r.root, name); err != nil {
			return err
		}
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, text, parser.ParseComments|parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("failed to read the package of %s: %w", name, err)
	}
	dir := path.Dir(name)
	p := r.packages[dir]
	if p == nil {
		p = &goPackage{name: file.Name.Name, words: map[string]bool{}}
		r.packages[dir] = p
	}
	for _, spec := range file.Imports {
		r.imports[strings.Trim(spec.Path.Value, `"`)] = true
	}
	if file.Doc != nil {
		p.doc = strings.TrimSpace(file.Doc.Text())
	}
	return nil
}

// exists reports whether a path, which may hold the wildcards of path.Match,
// is a file or folder of the repository.
func (r *repo) exists(name string) bool {
	if !strings.ContainsAny(name, "*?[") {
		return r.files[name] || r.dirs[name]
	}
	for _, all := range []map[string]bool{r.files, r.dirs} {
		for each := range all {
			if ok, err := path.Match(name, each); err == nil && ok {
				return true
			}
		}
	}
	return false
}
